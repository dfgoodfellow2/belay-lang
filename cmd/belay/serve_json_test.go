package main

import (
	"bytes"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/belay-lang/belay/interp"
)

// T-1 wire tests: a declared JSON body binds through the same schema binder the
// deterministic `run` path uses. Every rejection is a client-fault 400, except
// the truthful 413 for the byte cap and 415 for an explicit non-JSON type.

const jsonServeProgram = `body NewClaim {
  name: Tainted<String>
  value: Int
  ok: Bool
  tags: List<Tainted<String>>
}

route POST /claims public_write
  (n: Int)
  body NewClaim
  -> Int
  requires at_most(10, n)
{
  body.value
}
`

func newJSONServeRuntime(t *testing.T) *serveRuntime {
	t.Helper()
	path := writeRepoProgram(t, "json.belay", jsonServeProgram, "--listen")
	var out, errText bytes.Buffer
	rt, code := loadServe(path, serveConfig{seed: 1, fuel: interp.DefaultFuel, world: "demo"}, strings.NewReader(""), &out, &errText)
	if rt == nil {
		t.Fatalf("loadServe = code %d, want a runtime (stderr %q)", code, errText.String())
	}
	return rt
}

// postClaims sends one request to the JSON route with an explicit content type
// (empty means the header is absent) and returns the status and body.
func postClaims(t *testing.T, base, contentType, body string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, base+"/claims?n=1", strings.NewReader(body))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := (&http.Client{Timeout: 5_000_000_000}).Do(req)
	if err != nil {
		t.Fatalf("do: %v", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return resp.StatusCode, string(raw)
}

func TestServeJSONBodyValidBindsTypedFields(t *testing.T) {
	base := startHandler(t, newJSONServeRuntime(t))
	status, body := postClaims(t, base, "application/json",
		`{"name":"ada","value":7,"ok":true,"tags":["a","b"]}`)
	if status != http.StatusOK {
		t.Fatalf("status = %d, body = %q, want 200", status, body)
	}
	if strings.TrimSpace(body) != "7" {
		t.Fatalf("body = %q, want the bound Int value 7", body)
	}
	// A missing Content-Type is treated as JSON (many clients omit it).
	status, body = postClaims(t, base, "", `{"name":"ada","value":8,"ok":false,"tags":[]}`)
	if status != http.StatusOK || strings.TrimSpace(body) != "8" {
		t.Fatalf("absent content-type: status = %d, body = %q, want 200/8", status, body)
	}
}

func TestServeJSONBodyMissingAndNullAre400(t *testing.T) {
	base := startHandler(t, newJSONServeRuntime(t))
	for name, doc := range map[string]string{
		"missing": `{"name":"ada","value":7,"ok":true}`,
		"null":    `{"name":null,"value":7,"ok":true,"tags":[]}`,
	} {
		status, body := postClaims(t, base, "application/json", doc)
		if status != http.StatusBadRequest {
			t.Fatalf("%s: status = %d, body = %q, want 400", name, status, body)
		}
		if !strings.Contains(body, `"BadRequest.json"`) {
			t.Fatalf("%s: body = %q, want the BadRequest.json envelope", name, body)
		}
	}
}

func TestServeJSONBodyUnknownKeyIs400(t *testing.T) {
	base := startHandler(t, newJSONServeRuntime(t))
	status, body := postClaims(t, base, "application/json",
		`{"name":"ada","value":7,"ok":true,"tags":[],"extra":1}`)
	if status != http.StatusBadRequest || !strings.Contains(body, "BadRequest.json") {
		t.Fatalf("status = %d, body = %q, want 400 BadRequest.json", status, body)
	}
}

func TestServeJSONBodyFractionalIs400(t *testing.T) {
	base := startHandler(t, newJSONServeRuntime(t))
	status, body := postClaims(t, base, "application/json",
		`{"name":"ada","value":7.5,"ok":true,"tags":[]}`)
	if status != http.StatusBadRequest || !strings.Contains(body, "BadRequest.json") {
		t.Fatalf("status = %d, body = %q, want 400 BadRequest.json", status, body)
	}
}

func TestServeJSONBodyMalformedIs400(t *testing.T) {
	base := startHandler(t, newJSONServeRuntime(t))
	status, body := postClaims(t, base, "application/json", `{"name":`)
	if status != http.StatusBadRequest || !strings.Contains(body, "BadRequest.json") {
		t.Fatalf("status = %d, body = %q, want 400 BadRequest.json", status, body)
	}
}

func TestServeJSONBodyOversizedIs413(t *testing.T) {
	base := startHandler(t, newJSONServeRuntime(t))
	huge := `{"name":"` + strings.Repeat("a", serveMaxJSONBytes) + `","value":1,"ok":true,"tags":[]}`
	status, body := postClaims(t, base, "application/json", huge)
	if status != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, body = %q, want 413", status, body)
	}
	if !strings.Contains(body, "PayloadTooLarge") {
		t.Fatalf("body = %q, want the PayloadTooLarge envelope", body)
	}
}

func TestServeJSONBodyWrongContentTypeIs415(t *testing.T) {
	base := startHandler(t, newJSONServeRuntime(t))
	status, body := postClaims(t, base, "text/plain",
		`{"name":"ada","value":7,"ok":true,"tags":[]}`)
	if status != http.StatusUnsupportedMediaType {
		t.Fatalf("status = %d, body = %q, want 415", status, body)
	}
	if !strings.Contains(body, "UnsupportedMediaType") {
		t.Fatalf("body = %q, want the UnsupportedMediaType envelope", body)
	}
}

func TestServeJSONBodyDepthAndArrayCaps(t *testing.T) {
	base := startHandler(t, newJSONServeRuntime(t))
	deep := strings.Repeat("[", serveMaxJSONDepth+1) + "1" + strings.Repeat("]", serveMaxJSONDepth+1)
	status, body := postClaims(t, base, "application/json", deep)
	if status != http.StatusBadRequest || !strings.Contains(body, "BadRequest.json") {
		t.Fatalf("depth: status = %d, body = %q, want 400 BadRequest.json", status, body)
	}

	elems := make([]string, serveMaxJSONArray+1)
	for i := range elems {
		elems[i] = `"t"`
	}
	wide := `{"name":"ada","value":7,"ok":true,"tags":[` + strings.Join(elems, ",") + `]}`
	status, body = postClaims(t, base, "application/json", wide)
	if status != http.StatusBadRequest || !strings.Contains(body, "BadRequest.json") {
		t.Fatalf("array: status = %d, body = %q, want 400 BadRequest.json", status, body)
	}
}

func TestServeJSONBodyDeterministic(t *testing.T) {
	base := startHandler(t, newJSONServeRuntime(t))
	doc := `{"name":"ada","value":42,"ok":true,"tags":["a"]}`
	_, first := postClaims(t, base, "application/json", doc)
	_, second := postClaims(t, base, "application/json", doc)
	if first != second {
		t.Fatalf("responses differ: %q vs %q", first, second)
	}
}
