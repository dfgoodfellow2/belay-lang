package interp

// JSONValue is the transport-neutral tree a JSON request body decodes into
// (T-1). The adapter in `cmd/belay` owns the text parser and the hard caps
// (bytes, nesting depth, array length); the interpreter owns the schema binder.
// Keeping the tree here is what lets the deterministic `belay run` path and the
// socket path share one binder without the interpreter importing a decoder.
//
// The tree is deliberately untyped: a number keeps its raw JSON text so the
// binder can refuse a fractional value instead of silently truncating it, and
// object members keep source order for deterministic diagnostics.
type JSONKind int

const (
	JSONNull JSONKind = iota
	JSONBool
	JSONNumber
	JSONString
	JSONArray
	JSONObject
)

// JSONValue is one node of the neutral tree.
type JSONValue struct {
	Kind   JSONKind
	Bool   bool
	Num    string // raw JSON number text (never truncated)
	Str    string
	Array  []JSONValue
	Object []JSONMember
}

// JSONMember is one object member. Order is the JSON source order.
type JSONMember struct {
	Key   string
	Value JSONValue
}

// Member returns the member named key. A JSON object keeps duplicates out of
// the tree (the decoder refuses them), so the first match is the only match.
func (v JSONValue) Member(key string) (JSONValue, bool) {
	for _, m := range v.Object {
		if m.Key == key {
			return m.Value, true
		}
	}
	return JSONValue{}, false
}

// HasMember reports whether the object carries key.
func (v JSONValue) HasMember(key string) bool {
	_, ok := v.Member(key)
	return ok
}
