package dbproto

import (
	"bufio"
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

// TestRequestTableSelector rides the §3.2 pin: the table selector is a real
// wire field on every request, `table,omitempty`, and it is a table NAME —
// never SQL. Empty omits (the pre-declare shape the demo table resolves);
// present, it crosses on the frame, inside the MAC input the child rebuilds
// the claim from.
func TestRequestTableSelector(t *testing.T) {
	bare, err := json.Marshal(Request{ID: 1, Op: OpRowsFor})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(bare), `"table"`) {
		t.Fatalf("bare request = %s, want no table field", bare)
	}
	tagged, err := json.Marshal(Request{ID: 1, Op: OpRowsFor, Table: "notes"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(tagged), `"table":"notes"`) {
		t.Fatalf("tagged request = %s, want the table selector on the wire", tagged)
	}
	// The selector is a declared name, never a SQL fragment: the codec must
	// not be the place that sanitizes it (the child's allowlist is), but the
	// field must survive a round-trip byte-identically.
	var back Request
	if err := json.Unmarshal(tagged, &back); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if back.Table != "notes" {
		t.Fatalf("decoded selector = %q, want notes", back.Table)
	}
}

// TestScopeOrgField pins the atomic rename's wire half: the scope claim's
// org field is json `org` on both claim generations, beside owner — the field
// the MAC covers and the child's `org = ?`/`org = $1` predicate binds.
func TestScopeOrgField(t *testing.T) {
	b, err := json.Marshal(Scope{Kind: "org", Org: "sch1"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"org":"sch1"`) {
		t.Fatalf("scope = %s, want the org field on the wire", b)
	}
	var back Scope
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	if back.Org != "sch1" {
		t.Fatalf("decoded org = %q, want sch1", back.Org)
	}
}

// TestSchemaMetaRoundTrip pins the declare op's payload shape: the table
// name, the declared fields in order, and the per-field secrecy/queryable
// flags (all-false on the I1 shape, carried so the channel does not change
// shape when they gain meaning in I6/I7).
func TestSchemaMetaRoundTrip(t *testing.T) {
	meta := SchemaMeta{
		Table: "notes",
		Fields: []FieldMeta{
			{Name: "title", Type: "String"},
			{Name: "value", Type: "Int"},
		},
		Secrecy:   map[string]bool{"title": false},
		Queryable: map[string]bool{"value": true},
	}
	b, err := json.Marshal(meta)
	if err != nil {
		t.Fatal(err)
	}
	var back SchemaMeta
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatalf("decode: %v (%s)", err, b)
	}
	if back.Table != "notes" || len(back.Fields) != 2 ||
		back.Fields[0].Name != "title" || back.Fields[0].Type != "String" ||
		back.Fields[1].Name != "value" || back.Fields[1].Type != "Int" {
		t.Fatalf("decoded schema = %+v", back)
	}
	if back.Secrecy["title"] || !back.Queryable["value"] {
		t.Fatalf("decoded flags = %+v / %+v", back.Secrecy, back.Queryable)
	}
}

// TestDeclareTransport pins the declare op's transport: the op name rides the
// closed set, the schema rides the `schema` field of the same frame, and the
// frame is exactly what ReadFrame accepts — the metadata channel is an
// ordinary op in the MAC'd stream, not a sidecar.
func TestDeclareTransport(t *testing.T) {
	req := Request{
		ID: 7,
		Op: OpDeclare,
		Schema: &SchemaMeta{
			Table:  "notes",
			Fields: []FieldMeta{{Name: "title", Type: "String"}},
		},
	}
	b, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"op":"declare"`) || !strings.Contains(string(b), `"schema"`) {
		t.Fatalf("frame = %s, want op declare with schema metadata", b)
	}
	frame, err := FrameRequest(req)
	if err != nil {
		t.Fatal(err)
	}
	line, tooLong, rerr := ReadFrame(bufio.NewReader(bytes.NewReader(frame)), MaxFrameBytes)
	if rerr != nil || tooLong || !bytes.Equal(line, frame[:len(frame)-1]) {
		t.Fatalf("frame round-trip: line=%q tooLong=%v err=%v", line, tooLong, rerr)
	}
	var back Request
	if err := json.Unmarshal(line, &back); err != nil {
		t.Fatalf("decode frame: %v", err)
	}
	if back.Op != OpDeclare || back.Schema == nil || back.Schema.Table != "notes" {
		t.Fatalf("decoded frame = %+v", back)
	}
	// The schema field belongs to the declare op alone: a non-declare request
	// that carries one is a frame the child must refuse (the dispatch's rule;
	// the wire shape is pinned here so the field cannot silently drift away).
	carrier, _ := json.Marshal(Request{ID: 8, Op: OpRowsFor, Schema: &SchemaMeta{Table: "notes"}})
	if !strings.Contains(string(carrier), `"schema"`) {
		t.Fatalf("carrier frame = %s, want the schema field still present for the child to refuse", carrier)
	}
}

// TestIdentifierAllowlist pins the §11.5 defense: the table-name allowlist
// that gates the ONE interpolation in the system (`FROM <table>`). Legal
// identifiers pass; a quote, space, semicolon, dash, leading digit, dot, or
// empty string is refused — the child never interpolates an unvetted name.
func TestIdentifierAllowlist(t *testing.T) {
	legal := []string{"students", "notes", "_a", "a1_b2", "Z"}
	for _, name := range legal {
		if !ValidIdentifier(name) {
			t.Fatalf("ValidIdentifier(%q) = false, want true", name)
		}
	}
	illegal := []string{"", `notes"`, "notes; drop", "bad name", "9lives", "a-b", "a.b", "a'b"}
	for _, name := range illegal {
		if ValidIdentifier(name) {
			t.Fatalf("ValidIdentifier(%q) = true, want false", name)
		}
	}
}

// TestFieldVocabulary pins the declared-field checks: the closed 4-tag type
// vocabulary and the reserved tenancy names the declare op refuses.
func TestFieldVocabulary(t *testing.T) {
	for _, ok := range []string{"Int", "String", "Atom", "Bool"} {
		if !ValidFieldType(ok) {
			t.Fatalf("ValidFieldType(%q) = false, want true", ok)
		}
	}
	for _, bad := range []string{"", "Secret<String>", "List<Int>", "int", "Row", "Text"} {
		if ValidFieldType(bad) {
			t.Fatalf("ValidFieldType(%q) = true, want false", bad)
		}
	}
	for _, reserved := range TenancyFields {
		if !IsTenancyField(reserved) {
			t.Fatalf("IsTenancyField(%q) = false, want true", reserved)
		}
	}
	for _, ok := range []string{"title", "amount", "value", "org_name"} {
		if IsTenancyField(ok) {
			t.Fatalf("IsTenancyField(%q) = true, want false", ok)
		}
	}
}

// TestRefusalTexts pins the byte-exact refusal vocabulary the two children
// share: the parity harness compares `error` text across dialects, so the
// texts are contract, not prose.
func TestRefusalTexts(t *testing.T) {
	cases := []struct {
		got, want string
	}{
		{ErrorBadTableName(`notes"`), `table: selector "notes\"" is not a legal identifier (^[a-zA-Z_][a-zA-Z0-9_]*$)`},
		{ErrorUndeclaredTable("salaries"), `table: selector "salaries" is not a declared table (declare it with the declare op first)`},
		{ErrorRedeclaredTable("notes"), `declare: table "notes" is already declared (declare-once)`},
		{ErrorNoSchema(), "declare: the declare op requires schema metadata"},
		{ErrorBadFieldName("bad name"), `declare: field "bad name" is not a legal identifier (^[a-zA-Z_][a-zA-Z0-9_]*$)`},
		{ErrorReservedField("owner"), `declare: field "owner" collides with the reserved tenancy columns (id, owner, org, created_at)`},
		{ErrorDuplicateField("title"), `declare: field "title" is declared twice`},
		{ErrorBadFieldType("amount", "Secret<String>"), `declare: field "amount" has type "Secret<String>", outside the wire vocabulary (Int, String, Atom, Bool)`},
		{ErrorBadKeyField(`path"`), `declare: key field "path\"" is not a legal identifier (^[a-zA-Z_][a-zA-Z0-9_]*$)`},
		{ErrorOrphanKeyField("ghost"), `declare: the key metadata names "ghost", which is not a declared field (the key fields ride the declared fields exactly)`},
		{ErrorDuplicateKeyField("path"), `declare: the key metadata names "path" twice (the key fields ride once each)`},
		{ErrorKeyFieldSealedBlob("entry", "path"), `declare: table "entry" declares the key field "path" but the foreign's sealed-at-rest mode seals the whole fields blob; the key's UNIQUE index reads the plaintext blob, so a keyed table requires the fields-only mode — deliver BELAY_DB_SEAL=plain plus the seal key, or drop the key field`},
		{ErrorDuplicateKey("entry", "path", "/a"), `insert: table "entry" already carries a row whose key field "path" holds "/a" (a natural key is unique — insert_for inserts only and never replaces)`},
	}
	for i, c := range cases {
		if c.got != c.want {
			t.Fatalf("case %d: got %q, want %q", i, c.got, c.want)
		}
	}
}

// TestSchemaKeyFieldsRoundTrip pins the natural-key surface's wire shape
// (record-surface arc I1, design-record-surface §4.1): the key fields ride
// the declare payload as `key_fields,omitempty` — present, in declaration
// order, round-tripping byte-for-byte on a keyed table; absent (no field at
// all) on a keyless table, so the keyless declare frame is byte-identically
// the pre-arc shape.
func TestSchemaKeyFieldsRoundTrip(t *testing.T) {
	keyed := SchemaMeta{
		Table: "entry",
		Fields: []FieldMeta{
			{Name: "path", Type: "String"},
			{Name: "n", Type: "Int"},
		},
		KeyFields: []string{"path"},
	}
	b, err := json.Marshal(keyed)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"key_fields":["path"]`) {
		t.Fatalf("keyed schema = %s, want the key_fields field in declaration order", b)
	}
	var back SchemaMeta
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatalf("decode: %v (%s)", err, b)
	}
	if len(back.KeyFields) != 1 || back.KeyFields[0] != "path" {
		t.Fatalf("decoded key fields = %v, want [path]", back.KeyFields)
	}
	// Composite-ready: the slice is the surface, not a singular — whatever
	// rides, rides in order.
	composite := SchemaMeta{
		Table:     "pair",
		Fields:    []FieldMeta{{Name: "a", Type: "String"}, {Name: "b", Type: "Int"}},
		KeyFields: []string{"a", "b"},
	}
	b, err = json.Marshal(composite)
	if err != nil {
		t.Fatal(err)
	}
	var backComposite SchemaMeta
	if err := json.Unmarshal(b, &backComposite); err != nil {
		t.Fatalf("decode: %v (%s)", err, b)
	}
	if len(backComposite.KeyFields) != 2 || backComposite.KeyFields[0] != "a" || backComposite.KeyFields[1] != "b" {
		t.Fatalf("decoded composite key fields = %v, want [a b]", backComposite.KeyFields)
	}
	// The keyless shape: no field on the wire at all (omitempty).
	bare, err := json.Marshal(SchemaMeta{
		Table:  "notes",
		Fields: []FieldMeta{{Name: "title", Type: "String"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(bare), "key_fields") {
		t.Fatalf("keyless schema = %s, want no key_fields field (omitempty)", bare)
	}
}

// TestValidateSchemaKeys walks the natural-key metadata's contract (record-
// surface arc I1, §4.1): a legal declared key set accepts; a key name outside
// the identifier allowlist, an entry naming an UNdeclared field, and a
// double-named entry each refuse — the shared dbproto texts, so both dialect
// children refuse byte-identically on the wire. The walk is in declaration
// order, so the FIRST offender is the one named.
func TestValidateSchemaKeys(t *testing.T) {
	fields := func(names ...string) []FieldMeta {
		out := make([]FieldMeta, 0, len(names))
		for _, n := range names {
			out = append(out, FieldMeta{Name: n, Type: "String"})
		}
		return out
	}
	cases := []struct {
		name   string
		meta   *SchemaMeta
		refuse string // the refusal text's distinguishing prefix; "" accepts
	}{
		{"clean_single", &SchemaMeta{
			Table: "entry", Fields: fields("path", "n"), KeyFields: []string{"path"},
		}, ""},
		{"clean_composite_ready_slice", &SchemaMeta{
			Table: "pair", Fields: fields("a", "b"), KeyFields: []string{"a", "b"},
		}, ""},
		{"bad_identifier", &SchemaMeta{
			Table: "entry", Fields: fields("path"), KeyFields: []string{`path"`},
		}, ErrorBadKeyField(`path"`)},
		{"orphan_entry", &SchemaMeta{
			Table: "entry", Fields: fields("path"), KeyFields: []string{"ghost"},
		}, ErrorOrphanKeyField("ghost")},
		{"duplicate_entry", &SchemaMeta{
			Table: "entry", Fields: fields("path"), KeyFields: []string{"path", "path"},
		}, ErrorDuplicateKeyField("path")},
		{"first_offender_wins", &SchemaMeta{
			Table: "entry", Fields: fields("path"), KeyFields: []string{"ghost", `bad name`},
		}, ErrorOrphanKeyField("ghost")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateSchemaKeys(tc.meta)
			if tc.refuse == "" {
				if err != nil {
					t.Fatalf("ValidateSchemaKeys = %v, want accept", err)
				}
				return
			}
			if err == nil || err.Error() != tc.refuse {
				t.Fatalf("ValidateSchemaKeys = %v, want %q", err, tc.refuse)
			}
		})
	}
}
