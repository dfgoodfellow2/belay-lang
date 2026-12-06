package interp

// NET-1b-ii-b: the scripted gym transport. NET-1's transport is a deterministic
// test double (the foreign-conformance precedent): a test installs a response
// table keyed by host+path, and the gym returns those bytes. The real transport
// is the audited `go.net` foreign (NET-2). A miss is fail-closed (NetError.refused).

import (
	"strings"

	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/syntax"
)

// NetConfig is a net capability's declared transport config (bytes and millis).
type NetConfig struct {
	MaxBytes  int64
	ConnectMS int64
	TotalMS   int64
}

// NetResponse is one scripted response: HTTP status, body bytes, and a scripted
// delay (to exercise the connect/total timeouts deterministically).
type NetResponse struct {
	Status  int
	Body    string
	DelayMS int64
	// JSON is the PRE-PARSED body tree for the scripted gym path (NET-1c). The
	// test data is structured, so the transport does the parse and the
	// interpreter never parses text on this path. Nil means no tree (a
	// body_json decode then fails closed on the gym path).
	JSON *JSONValue
}

// jsonTreeValue carries a pre-parsed JSON tree on a Response record's internal
// `__json` field (the gym decode path). It is not app-visible as a typed field.
type jsonTreeValue struct{ Tree JSONValue }

func (jsonTreeValue) isValue() {}

// NetHostValue is the sealed scoped client: a host bound at `net.host(h)` plus
// the capability's transport config. Request verbs dispatch on it.
type NetHostValue struct {
	Host      string
	MaxBytes  int64
	ConnectMS int64
	TotalMS   int64
}

func (NetHostValue) isValue() {}

// SetNetResponses installs the scripted transport table, keyed host+"\x00"+path.
// Tests call it; without it every request misses and fails closed.
func (g *Gym) SetNetResponses(responses map[string]NetResponse) {
	g.netResponses = responses
}

// netKey is the scripted-table key.
func netKey(host, path string) string { return host + "\x00" + path }

// resultErrNet builds `Result.err(NetError.<case>)`.
func resultErrNet(caseName string) Value {
	return EnumValue{
		Type:    baseResultType,
		Case:    "err",
		Payload: EnumValue{Type: "NetError", Case: caseName},
	}
}

// netResponseValue builds the `Response{status, body}` record. The body is a
// String value; its declared field type carries `Tainted<String>` (taint is
// static), so the value itself is a plain StringValue.
func netResponseValue(r NetResponse) Value {
	fields := map[string]Value{
		"status": IntValue(r.Status),
		"body":   StringValue(r.Body),
	}
	if r.JSON != nil {
		fields["__json"] = jsonTreeValue{Tree: *r.JSON}
	}
	return &RecordValue{
		Type:   "Response",
		Order:  []string{"status", "body"},
		Fields: fields,
	}
}

// dispatchNetHost runs the request verbs against the scripted transport:
//   - miss -> Result.err(NetError.refused) (fail closed)
//   - body over max_response_bytes -> Result.err(NetError.refused) (the cap;
//     recorded: the cap reuses `refused` — a dedicated code is a follow-up)
//   - scripted delay over connect/total -> Result.err(NetError.timeout)
//   - 2xx -> Result.ok(Response); else Result.err(NetError.status)
func (in *Interp) dispatchNetHost(n NetHostValue, method string, args []Value, line, col int) (Value, *belayerr.Err) {
	var path string
	var bodyStr string
	switch method {
	case "get":
		if len(args) != 1 {
			return nil, belayerr.Runtime(line, col, "`net.get` expects 1 argument (path)")
		}
		s, ok := args[0].(StringValue)
		if !ok {
			return nil, belayerr.Runtime(line, col, "`net.get` path must be a String")
		}
		path = string(s)
	case "post":
		if len(args) != 2 {
			return nil, belayerr.Runtime(line, col, "`net.post` expects 2 arguments (path, body)")
		}
		s, ok := args[0].(StringValue)
		if !ok {
			return nil, belayerr.Runtime(line, col, "`net.post` path must be a String")
		}
		path = string(s)
		// The body is rendered as JSON (the TF-4b encode direction). The
		// scripted table keys on host+path; the body bytes are not part of the
		// key in NET-1. The production path sends them to go.net.
		bodyStr = RenderJSON(args[1])
	default:
		return nil, belayerr.Runtime(line, col,
			"`NetHost` has no method `"+method+"`",
			"the scoped client methods are `get` and `post`")
	}
	httpMethod := "GET"
	if method == "post" {
		httpMethod = "POST"
	}

	// The scripted table (when installed) is the deterministic test story and
	// takes precedence.
	if in.gym != nil && in.gym.netResponses != nil {
		resp, ok := in.gym.netResponses[netKey(n.Host, path)]
		if !ok {
			return resultErrNet("refused"), nil
		}
		if n.MaxBytes > 0 && int64(len(resp.Body)) > n.MaxBytes {
			return resultErrNet("refused"), nil
		}
		if (n.ConnectMS > 0 && resp.DelayMS > n.ConnectMS) ||
			(n.TotalMS > 0 && resp.DelayMS > n.TotalMS) {
			return resultErrNet("timeout"), nil
		}
		if resp.Status >= 200 && resp.Status < 300 {
			return resultOK(netResponseValue(resp)), nil
		}
		return resultErrNet("status"), nil
	}

	// The production path: the declared go.net foreign (NET-2b). The net
	// capability SYNTHESIZES the call into the declared surface; the audit
	// machinery stays keyed to the declaration.
	if in.gym != nil && in.gym.foreign != nil && in.prog != nil {
		if decl := in.prog.Foreigns["go.net"]; decl != nil && in.gym.foreign.Has(decl.Name) {
			fargs := []Value{
				AtomValue(".request"), StringValue(n.Host), StringValue(path),
				AtomValue(httpMethod), StringValue(bodyStr),
				IntValue(n.MaxBytes), IntValue(n.ConnectMS), IntValue(n.TotalMS),
			}
			v, ferr := in.gym.foreign.Call(decl, fargs, line, col)
			if ferr != nil {
				return resultErrNet("refused"), nil
			}
			return netFromEvidence(v), nil
		}
	}
	return resultErrNet("refused"), nil
}

// netFromEvidence maps the go.net evidence Row to the Result<Response,NetError>
// contract: refused evidence is refused/timeout (a deadline names timeout); a
// 2xx status is ok(Response); any other status is err(status).
func netFromEvidence(v Value) Value {
	row, ok := v.(*RowValue)
	if !ok {
		return resultErrNet("refused")
	}
	if b, isBool := row.Fields["refused"].(BoolValue); isBool && bool(b) {
		reason := ""
		if s, isStr := row.Fields["reason"].(StringValue); isStr {
			reason = string(s)
		}
		if strings.Contains(reason, "timeout") || strings.Contains(reason, "deadline") {
			return resultErrNet("timeout")
		}
		return resultErrNet("refused")
	}
	status := int(coreRowInt(row, "status"))
	body := coreRowString(row, "body")
	if status >= 200 && status < 300 {
		return resultOK(netResponseValue(NetResponse{Status: status, Body: body}))
	}
	return resultErrNet("status")
}

// dispatchResponse runs the Response decode. The tree comes from the internal
// `__json` field on the gym (scripted, pre-parsed) path, or from the installed
// adapter JSON decoder on the serve path. The schema binder is the existing
// bindBodyRecord (exact-Decimal capture); a bind failure — including a
// fractional number for an Int field — is Result.err(NetError.refused).
func (in *Interp) dispatchResponse(rv *RecordValue, method string, args []Value, line, col int) (Value, *belayerr.Err) {
	if method != "body_json" {
		return nil, belayerr.Runtime(line, col,
			"`Response` has no method `"+method+"`",
			"the response decode method is `body_json(schema)`")
	}
	if len(args) != 1 {
		return nil, belayerr.Runtime(line, col, "`body_json` expects 1 argument (a body-schema name)")
	}
	name, ok := args[0].(StringValue)
	if !ok {
		return nil, belayerr.Runtime(line, col, "`body_json` schema name must be a String")
	}
	var tree JSONValue
	if tv, has := rv.Fields["__json"].(jsonTreeValue); has {
		// The gym scripted path: the transport already parsed the tree.
		tree = tv.Tree
	} else if in.decodeJSON != nil {
		// The serve path: the adapter-owned parser, installed as a hook.
		b, _ := rv.Fields["body"].(StringValue)
		t, parsed := in.decodeJSON(string(b))
		if !parsed {
			return resultErrNet("refused"), nil
		}
		tree = t
	} else {
		return resultErrNet("refused"), nil
	}
	// bodyFieldErr dereferences rt.Fn.Line/Col and rt.Label(), so the decode
	// passes a synthetic non-nil Route (never nil).
	rt := &Route{Method: "POST", Path: "net", Fn: &Func{Line: line, Col: col}}
	typ := &syntax.Type{Kind: syntax.TypeName, Name: string(name)}
	v, berr := in.bindBodyRecord(rt, typ, tree, 0)
	if berr != nil {
		return resultErrNet("refused"), nil
	}
	return resultOK(v), nil
}
