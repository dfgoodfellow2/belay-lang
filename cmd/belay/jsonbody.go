package main

// T-1: JSON request body decoding lives in the adapter, beside the form parse.
// The interpreter core gains no JSON library: this file turns request text into
// the neutral `interp.JSONValue` tree, enforcing the hard caps while parsing
// (never after), and the interpreter's shared binder applies the schema and
// taint rules. Decoding is called only AFTER the identity preflight.

import (
	"encoding/json"
	"fmt"
	"io"

	"github.com/belay-lang/belay/interp"
)

const (
	// serveMaxJSONBytes mirrors the form bound and the db-wire frame bound:
	// one MiB. A larger body is refused with 413, never buffered without a
	// bound.
	serveMaxJSONBytes = 1 << 20

	// serveMaxJSONDepth bounds object/array nesting while decoding. A deeper
	// tree is a 400, checked before allocation grows without bound.
	serveMaxJSONDepth = 8

	// serveMaxJSONArray bounds one array's element count. The global cap is the
	// v1 floor; a per-field `List<T> at_most(N)` annotation is a named future.
	serveMaxJSONArray = 1024
)

// jsonBodyError is one fail-closed decode rejection. Every kind is a client
// fault (400); the adapter distinguishes only the oversized case (413), which
// `http.MaxBytesReader` reports separately.
type jsonBodyError struct {
	kind string
	msg  string
}

func (e *jsonBodyError) Error() string { return e.kind + ": " + e.msg }

func jsonBodyErr(kind, msg string) *jsonBodyError {
	return &jsonBodyError{kind: kind, msg: msg}
}

// decodeJSONBodyBytes parses one JSON document into the neutral tree. It
// enforces the depth and array caps DURING the walk (a recursive token scan, so
// no unbounded allocation), refuses duplicate object keys, refuses a second
// top-level value, and keeps every number as its raw JSON text so the binder can
// reject a fractional value instead of truncating it.
func decodeJSONBodyBytes(data []byte) (interp.JSONValue, error) {
	dec := json.NewDecoder(newByteReader(data))
	dec.UseNumber()
	v, err := decodeJSONValue(dec, 0)
	if err != nil {
		return interp.JSONValue{}, err
	}
	if tok, err := dec.Token(); err != io.EOF {
		if err != nil {
			return interp.JSONValue{}, jsonBodyErr("malformed", err.Error())
		}
		return interp.JSONValue{}, jsonBodyErr("malformed", fmt.Sprintf("trailing token after the JSON value: %v", tok))
	}
	return v, nil
}

// decodeJSONValue reads exactly one JSON value. depth counts enclosing
// containers; a new object or array at depth+1 above the cap is refused.
func decodeJSONValue(dec *json.Decoder, depth int) (interp.JSONValue, error) {
	tok, err := dec.Token()
	if err != nil {
		if err == io.EOF {
			return interp.JSONValue{}, jsonBodyErr("malformed", "the body is empty")
		}
		return interp.JSONValue{}, jsonBodyErr("malformed", err.Error())
	}
	switch t := tok.(type) {
	case json.Delim:
		switch t {
		case '{':
			if depth+1 > serveMaxJSONDepth {
				return interp.JSONValue{}, jsonBodyErr("depth", fmt.Sprintf("object nesting exceeds %d", serveMaxJSONDepth))
			}
			v := interp.JSONValue{Kind: interp.JSONObject}
			seen := make(map[string]bool)
			for dec.More() {
				kt, err := dec.Token()
				if err != nil {
					return interp.JSONValue{}, jsonBodyErr("malformed", err.Error())
				}
				key, ok := kt.(string)
				if !ok {
					return interp.JSONValue{}, jsonBodyErr("malformed", "an object key is not a string")
				}
				if seen[key] {
					return interp.JSONValue{}, jsonBodyErr("malformed", "duplicate object key "+key)
				}
				seen[key] = true
				child, err := decodeJSONValue(dec, depth+1)
				if err != nil {
					return interp.JSONValue{}, err
				}
				v.Object = append(v.Object, interp.JSONMember{Key: key, Value: child})
			}
			end, err := dec.Token()
			if err != nil {
				return interp.JSONValue{}, jsonBodyErr("malformed", err.Error())
			}
			if d, ok := end.(json.Delim); !ok || d != '}' {
				return interp.JSONValue{}, jsonBodyErr("malformed", "unterminated object")
			}
			return v, nil
		case '[':
			if depth+1 > serveMaxJSONDepth {
				return interp.JSONValue{}, jsonBodyErr("depth", fmt.Sprintf("array nesting exceeds %d", serveMaxJSONDepth))
			}
			v := interp.JSONValue{Kind: interp.JSONArray}
			for dec.More() {
				if len(v.Array) >= serveMaxJSONArray {
					return interp.JSONValue{}, jsonBodyErr("array", fmt.Sprintf("an array exceeds %d elements", serveMaxJSONArray))
				}
				child, err := decodeJSONValue(dec, depth+1)
				if err != nil {
					return interp.JSONValue{}, err
				}
				v.Array = append(v.Array, child)
			}
			end, err := dec.Token()
			if err != nil {
				return interp.JSONValue{}, jsonBodyErr("malformed", err.Error())
			}
			if d, ok := end.(json.Delim); !ok || d != ']' {
				return interp.JSONValue{}, jsonBodyErr("malformed", "unterminated array")
			}
			return v, nil
		}
		return interp.JSONValue{}, jsonBodyErr("malformed", "unexpected delimiter "+t.String())
	case string:
		return interp.JSONValue{Kind: interp.JSONString, Str: t}, nil
	case bool:
		return interp.JSONValue{Kind: interp.JSONBool, Bool: t}, nil
	case nil:
		return interp.JSONValue{Kind: interp.JSONNull}, nil
	case json.Number:
		return interp.JSONValue{Kind: interp.JSONNumber, Num: t.String()}, nil
	}
	return interp.JSONValue{}, jsonBodyErr("malformed", "unexpected JSON token")
}

// byteReader adapts a byte slice without importing bytes into the adapter's
// dependency set twice; json.Decoder only needs an io.Reader.
type byteReader struct {
	data []byte
	off  int
}

func newByteReader(data []byte) *byteReader { return &byteReader{data: data} }

func (r *byteReader) Read(p []byte) (int, error) {
	if r.off >= len(r.data) {
		return 0, io.EOF
	}
	n := copy(p, r.data[r.off:])
	r.off += n
	return n, nil
}
