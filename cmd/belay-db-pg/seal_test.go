// seal_test.go is sealed-at-rest I6 (§9) at the postgres child's framing
// seam: the JSONB string round trip, byte-pure so it needs no server. A
// sealed blob is not JSON, so it crosses into the `fields` JSONB column as a
// QUOTED JSON string (quotedJSON on write) and comes back through
// `fields::text` with its quotes on (sealedFromStored on read); a JSON
// object row — legacy plaintext, a plain-mode row, or a fields-only payload
// with envelopes inside — never unquotes. The I7 Secret-field tests pin the
// field layer's at-rest evidence over the same framing chain, byte-pure:
// the fields-only mode stores the `belay_secret` envelope and NOT the
// plaintext, the sealed mode carries envelopes INSIDE the `sealed:` blob,
// and the declare gate refuses a Secret field into a keyless child
// byte-identically with the sqlite twin.
package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/belay-lang/belay/internal/dbproto"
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

// ---------------------------------------------------------------------------
// The Secret<String> field layer's at-rest evidence (I7, §9.2.3) — byte-pure
// over the same helpers the child's write/read paths call
// ---------------------------------------------------------------------------

// secretTestKeyring builds the era-1 keyring behind a fixed test key, the
// same shape the door delivers (`era=<n>:<64 hex>`).
func secretTestKeyring() *dbseal.Keyring {
	key := make([]byte, 32)
	for i := range key {
		key[i] = 0x11
	}
	return &dbseal.Keyring{Era: 1, Key: key}
}

// secretTestRow is the fields map the evidence drives: a plain String, the
// Secret field, and an Int — the envelope must replace exactly the Secret
// field and nothing else.
func secretTestRow(token string) map[string]dbproto.Value {
	return map[string]dbproto.Value{
		"name":  dbproto.NewString("field-name-marker"),
		"token": dbproto.NewString(token),
		"value": dbproto.NewInt(10),
	}
}

// TestSecretFieldsOnlyAtRestFraming is the ciphertext-under-plain evidence in
// this child's framing chain: under the fields-only mode (`plain` + key) the
// write path's payload carries the `belay_secret` envelope and NOT the Secret
// field's plaintext, the payload is a JSON OBJECT (it rides bare into the
// JSONB column — quotedJSON is the blob seal's framing only), the read side
// never mistakes it for a sealed blob, and the full OpenRow read rule returns
// the plaintext. The keyless posture meeting the same stored bytes is the
// loud ErrFieldNoKey canary.
func TestSecretFieldsOnlyAtRestFraming(t *testing.T) {
	mode := dbseal.Mode{Blob: false, Fields: secretTestKeyring()}
	const marker = "sk-live-pg-marker-omega-9"
	stored, err := mode.StoreRow("students", secretTestRow(marker), []string{"token"})
	if err != nil {
		t.Fatalf("StoreRow: %v", err)
	}
	if !strings.Contains(stored, dbseal.FieldEnvelopeKey) {
		t.Fatalf("stored payload has no field envelope marker: %q", stored)
	}
	if strings.Contains(stored, marker) {
		t.Fatalf("stored payload contains the Secret field's plaintext %q — the envelope did not seal it", marker)
	}
	if strings.Contains(stored, dbseal.Prefix) {
		t.Fatalf("stored payload carries the sealed-blob framing under the declared `plain` mode")
	}
	if !strings.Contains(stored, "field-name-marker") {
		t.Fatalf("the PLAIN String field should stay plaintext (only Secret fields envelope): %q", stored)
	}
	// JSONB framing: an object payload rides bare; the read side sees a JSON
	// object, never a sealed blob.
	if !strings.HasPrefix(stored, "{") {
		t.Fatalf("a fields-only payload must be a JSON object, got %q", stored[:min(len(stored), 1)])
	}
	if _, sealed := sealedFromStored(stored); sealed {
		t.Fatalf("a fields-only payload was reported sealed; it must decode as a JSON object")
	}
	// The full read rule over the stored bytes.
	fields, err := mode.OpenRow("students", stored)
	if err != nil {
		t.Fatalf("OpenRow: %v", err)
	}
	if got := *fields["token"].S; got != marker {
		t.Fatalf("OpenRow token = %q, want the plaintext %q", got, marker)
	}
	// The keyless canary over the same bytes: an envelope with no key refuses
	// loudly, never silent garbage.
	if _, err := (dbseal.Mode{}).OpenRow("students", stored); err == nil || !strings.Contains(err.Error(), "individually sealed Secret field") {
		t.Fatalf("keyless OpenRow over an envelope = %v, want the ErrFieldNoKey canary", err)
	}
}

// TestSecretSealedModeAtRestFraming pins the sealed-mode half of the
// double-seal resolution over this child's framing chain: the write path's
// payload carries the `sealed:` framing (quotedJSON puts it into the JSONB
// column as a string literal, sealedFromStored brings it back), and the
// ENVELOPES ride INSIDE the encrypted blob — neither the plaintext nor the
// envelope marker appears outside it. Opening the blob under the child's own
// key shows the envelope inside; the full OpenRow read rule over the exact
// stored bytes returns the plaintext; a `plain`-declared child meeting the
// blob is the loud ErrPlainMode canary.
func TestSecretSealedModeAtRestFraming(t *testing.T) {
	kr := secretTestKeyring()
	mode := dbseal.Mode{Blob: true, Fields: kr}
	const marker = "sk-live-pg-sealed-marker-nova-4"
	blob, err := mode.StoreRow("students", secretTestRow(marker), []string{"token"})
	if err != nil {
		t.Fatalf("StoreRow: %v", err)
	}
	if !strings.HasPrefix(blob, dbseal.Prefix+"1:") {
		t.Fatalf("sealed-mode payload = %q, want the `sealed:` framing", blob)
	}
	if strings.Contains(blob, marker) || strings.Contains(blob, dbseal.FieldEnvelopeKey) {
		t.Fatalf("the plaintext or the envelope marker leaked outside the encrypted blob")
	}
	// The JSONB framing chain: quoted on write, unquoted on read.
	quoted := quotedJSON(blob)
	blobBack, sealed := sealedFromStored(quoted)
	if !sealed || blobBack != blob {
		t.Fatalf("the JSONB framing round trip lost the blob (got %q, sealed=%v)", blobBack, sealed)
	}
	// The envelope rides INSIDE the blob: open it under the child's own key.
	pt, err := kr.Open("students", blob)
	if err != nil {
		t.Fatalf("the stored blob did not open under its own key: %v", err)
	}
	if !strings.Contains(string(pt), dbseal.FieldEnvelopeKey) {
		t.Fatalf("the opened blob carries no field envelope — the Secret field was not enveloped before the blob seal")
	}
	if strings.Contains(string(pt), marker) {
		t.Fatalf("the opened blob carries the Secret field's plaintext outside the envelope")
	}
	fields, err := mode.OpenRow("students", blob)
	if err != nil {
		t.Fatalf("OpenRow: %v", err)
	}
	if got := *fields["token"].S; got != marker {
		t.Fatalf("OpenRow token = %q, want the plaintext %q", got, marker)
	}
	// The plain-declared child's canary over the exact stored bytes.
	if _, err := (dbseal.Mode{}).OpenRow("students", blob); err == nil || !strings.Contains(err.Error(), "plaintext") {
		t.Fatalf("keyless OpenRow over a sealed blob = %v, want the ErrPlainMode canary", err)
	}
}

// TestSecretFieldDeclareGate pins the fields-key rule and the secrecy
// metadata's contract at THIS child's declare op, byte-identically with the
// sqlite twin (the parity harness compares these texts): a Secret<String>
// field into a keyless plaintext posture is the byte-identical
// ErrorSecretFieldNoKey refusal, orphan secrecy flags and a flagged
// non-String field refuse, and the refusals fire before the registry take so
// the name stays unconsumed. The declare refusals all precede the DDL, so
// the nil pool is never touched — the same nil-pool discipline
// TestRunLoopRefusalsBeforeSQL established.
func TestSecretFieldDeclareGate(t *testing.T) {
	dp := dataPlane{tables: newTableSet(), seal: dbseal.Mode{}} // keyless plain
	secretMeta := func() *dbproto.SchemaMeta {
		return &dbproto.SchemaMeta{
			Table: "students",
			Fields: []dbproto.FieldMeta{
				{Name: "name", Type: "String"},
				{Name: "token", Type: "String"},
			},
			Secrecy: map[string]bool{"token": true},
		}
	}
	t.Run("no_key", func(t *testing.T) {
		resp := dispatch(context.Background(), nil, newBatchSet(), dbproto.Request{ID: 1, Op: dbproto.OpDeclare, Schema: secretMeta()}, dp)
		if resp.OK {
			t.Fatalf("a Secret field declared into a keyless child = %+v, want the fields-key refusal", resp)
		}
		if want := dbproto.ErrorSecretFieldNoKey("students", "token"); resp.Error != want {
			t.Fatalf("error = %q, want the byte-identical %q", resp.Error, want)
		}
	})
	t.Run("orphan_flag", func(t *testing.T) {
		meta := &dbproto.SchemaMeta{
			Table:   "students",
			Fields:  []dbproto.FieldMeta{{Name: "name", Type: "String"}},
			Secrecy: map[string]bool{"ghost": true},
		}
		resp := dispatch(context.Background(), nil, newBatchSet(), dbproto.Request{ID: 2, Op: dbproto.OpDeclare, Schema: meta}, dp)
		if resp.OK {
			t.Fatalf("an orphan secrecy flag = %+v, want the refusal", resp)
		}
		if want := dbproto.ErrorOrphanSecrecyFlag("ghost"); resp.Error != want {
			t.Fatalf("error = %q, want the byte-identical %q", resp.Error, want)
		}
	})
	t.Run("not_string", func(t *testing.T) {
		meta := &dbproto.SchemaMeta{
			Table:   "students",
			Fields:  []dbproto.FieldMeta{{Name: "amount", Type: "Int"}},
			Secrecy: map[string]bool{"amount": true},
		}
		resp := dispatch(context.Background(), nil, newBatchSet(), dbproto.Request{ID: 3, Op: dbproto.OpDeclare, Schema: meta}, dp)
		if resp.OK {
			t.Fatalf("a flagged non-String field = %+v, want the refusal", resp)
		}
		if want := dbproto.ErrorSecretFieldNotString("amount", "Int"); resp.Error != want {
			t.Fatalf("error = %q, want the byte-identical %q", resp.Error, want)
		}
	})
	t.Run("name_unconsumed", func(t *testing.T) {
		// Every refusal above fired BEFORE the registry take: the name was
		// never registered (declare-once did not consume it).
		if dp.tables.allows("students") {
			t.Fatalf("the declare refusals consumed the name")
		}
	})
}
