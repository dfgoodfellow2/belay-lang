package interp

import "testing"

// TestMapRouteResponseReply pins the T-2 response vocabulary case by case: the
// status lives in the Reply case, `created` carries a Location, `no_content`
// carries no body, and the conflict/unprocessable reason is operator-only.
func TestMapRouteResponseReply(t *testing.T) {
	ok := MapRouteResponse(EnumValue{
		Type:     baseReplyType,
		Case:     "ok",
		Payload:  IntValue(7),
		Payloads: []Value{IntValue(7)},
	})
	if ok.Status != RouteStatusOK || ok.Value != IntValue(7) || !ok.JSON {
		t.Fatalf("Reply.ok = %+v, want 200, value 7, JSON", ok)
	}

	created := MapRouteResponse(EnumValue{
		Type:     baseReplyType,
		Case:     "created",
		Payload:  IntValue(9),
		Payloads: []Value{IntValue(9), StringValue("/items/9")},
	})
	if created.Status != RouteStatusCreated {
		t.Fatalf("Reply.created status = %d, want 201", created.Status)
	}
	if created.Value != IntValue(9) {
		t.Fatalf("Reply.created value = %s, want 9", Render(created.Value))
	}
	if created.Location != "/items/9" {
		t.Fatalf("Reply.created location = %q, want /items/9", created.Location)
	}
	if !created.JSON {
		t.Fatalf("Reply.created JSON = false, want true")
	}

	none := MapRouteResponse(EnumValue{Type: baseReplyType, Case: "no_content"})
	if none.Status != RouteStatusNoContent || none.Value != nil {
		t.Fatalf("Reply.no_content = %+v, want 204 with no value", none)
	}
	if none.Error != "" || none.Location != "" {
		t.Fatalf("Reply.no_content carried an error/location: %+v", none)
	}

	conflict := MapRouteResponse(EnumValue{
		Type:     baseReplyType,
		Case:     "conflict",
		Payload:  EnumValue{Type: "Conflict", Case: "duplicate"},
		Payloads: []Value{EnumValue{Type: "Conflict", Case: "duplicate"}},
	})
	if conflict.Status != RouteStatusConflict || conflict.Error != "Conflict" {
		t.Fatalf("Reply.conflict = %+v, want 409 Conflict", conflict)
	}
	if conflict.LogReason == "" {
		t.Fatalf("Reply.conflict lost its operator-only reason")
	}

	unprocessable := MapRouteResponse(EnumValue{
		Type:     baseReplyType,
		Case:     "unprocessable",
		Payload:  EnumValue{Type: "Conflict", Case: "duplicate"},
		Payloads: []Value{EnumValue{Type: "Conflict", Case: "duplicate"}},
	})
	if unprocessable.Status != RouteStatusUnprocessableEntity || unprocessable.Error != "Unprocessable" {
		t.Fatalf("Reply.unprocessable = %+v, want 422 Unprocessable", unprocessable)
	}
	if unprocessable.LogReason == "" {
		t.Fatalf("Reply.unprocessable lost its operator-only reason")
	}
}

// TestMapRouteResponseReplyErrAndDbError pins Reply.err delegation and the two
// new DbError rows. Everything unmapped stays the coarse 500.
func TestMapRouteResponseReplyErrAndDbError(t *testing.T) {
	denied := MapRouteResponse(EnumValue{
		Type:     baseReplyType,
		Case:     "err",
		Payload:  EnumValue{Type: "AuthError", Case: "denied"},
		Payloads: []Value{EnumValue{Type: "AuthError", Case: "denied"}},
	})
	if denied.Status != RouteStatusUnauthorized || denied.Error != "AuthError.denied" {
		t.Fatalf("Reply.err(AuthError.denied) = %+v, want 401", denied)
	}

	unknown := MapRouteResponse(EnumValue{
		Type:     baseReplyType,
		Case:     "err",
		Payload:  EnumValue{Type: "Conflict", Case: "duplicate"},
		Payloads: []Value{EnumValue{Type: "Conflict", Case: "duplicate"}},
	})
	if unknown.Status != RouteStatusInternal || unknown.Error != "internal" {
		t.Fatalf("Reply.err(unknown) = %+v, want coarse 500", unknown)
	}

	for _, caseName := range []string{"conflict", "stale"} {
		resp := MapRouteResponse(EnumValue{
			Type:     baseResultType,
			Case:     "err",
			Payload:  EnumValue{Type: "DbError", Case: caseName},
			Payloads: []Value{EnumValue{Type: "DbError", Case: caseName}},
		})
		if resp.Status != RouteStatusConflict || resp.Error != "Conflict" {
			t.Fatalf("Result.err(DbError.%s) = %+v, want 409 Conflict", caseName, resp)
		}
	}
	deniedDb := MapRouteResponse(EnumValue{
		Type:     baseResultType,
		Case:     "err",
		Payload:  EnumValue{Type: "DbError", Case: "denied"},
		Payloads: []Value{EnumValue{Type: "DbError", Case: "denied"}},
	})
	if deniedDb.Status != RouteStatusInternal {
		t.Fatalf("Result.err(DbError.denied) = %+v, want coarse 500", deniedDb)
	}

	unknownReply := MapRouteResponse(EnumValue{Type: baseReplyType, Case: "invented"})
	if unknownReply.Status != RouteStatusInternal || unknownReply.Error != "internal" {
		t.Fatalf("unknown Reply case = %+v, want coarse 500", unknownReply)
	}
}

// TestRenderJSONDeterministic pins the body encoder: record fields use
// declaration order, row and map keys sort, strings are JSON-escaped, and the
// same value always produces the same bytes.
func TestRenderJSONDeterministic(t *testing.T) {
	rec := &RecordValue{
		Type:   "Account",
		Order:  []string{"id", "name"},
		Fields: map[string]Value{"id": IntValue(7), "name": StringValue("a\"b\n")},
	}
	want := `{"id":7,"name":"a\"b\n"}`
	if got := RenderJSON(rec); got != want {
		t.Fatalf("RenderJSON(record) = %q, want %q", got, want)
	}
	if got := RenderJSON(rec); got != want {
		t.Fatalf("RenderJSON not deterministic: %q then %q", want, got)
	}

	list := ListValue{IntValue(1), StringValue("x"), BoolValue(true)}
	if got := RenderJSON(list); got != `[1,"x",true]` {
		t.Fatalf("RenderJSON(list) = %q", got)
	}

	row := &RowValue{Fields: map[string]Value{"b": IntValue(2), "a": IntValue(1)}}
	if got := RenderJSON(row); got != `{"a":1,"b":2}` {
		t.Fatalf("RenderJSON(row) = %q, want sorted keys", got)
	}

	m := mapSetValue(mapSetValue(MapValue{}, StringValue("b"), IntValue(2)), StringValue("a"), IntValue(1))
	if got := RenderJSON(m); got != `{"a":1,"b":2}` {
		t.Fatalf("RenderJSON(map) = %q, want sorted key order", got)
	}
	// Canonicality: the reverse construction order renders the same bytes.
	m2 := mapSetValue(mapSetValue(MapValue{}, StringValue("a"), IntValue(1)), StringValue("b"), IntValue(2))
	if RenderJSON(m) != RenderJSON(m2) {
		t.Fatalf("RenderJSON not canonical: %q vs %q", RenderJSON(m), RenderJSON(m2))
	}
}
