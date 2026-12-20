// Package dbproto is the newline-JSON wire vocabulary shared by Belay's
// persistent data-foreign children (the bundled sqlite child `belay-db`, and
// the pack-shipped children that follow it) and the interpreter that drives
// them. It is the protocol both engines speak, extracted from the sqlite child
// and the interpreter in pack-ization increment 2 so no second child copies it:
//
//	{"id":1,"op":"rows_for","scope":{"kind":"Student","owner":"s1",...}}
//	{"id":1,"ok":true,"rows":[{"fields":{"id":{"i":1},...}}]}
//
// One request frame per line, one response frame per line, over the child's
// stdio. The package holds only the vocabulary the two sides must agree on:
// the wire types (Request/Response/Scope/Row/Value and the exact-one tagged
// codec), the op names, the framing, and the `protocol:` error vocabulary.
// Everything a child does with the vocabulary — dispatch, scope verification,
// the WHERE-clause pushdown, DDL and seeding — stays in that child's main; the
// interpreter's spawn/pipe handling and belt re-application stay in interp.
//
// Dialect-neutral by construction: no package here (and no importer of it)
// builds SQL text. A scoped verb carries its scope as data; every value
// crosses as a tagged parameter. SQL never crosses the seam in the program
// direction on any engine.
//
// Trusted consumer: the wire is spoken between the interpreter (the trusted
// consumer) and a child it spawned. The unscoped raw `row`/`rows`/`count` ops
// exist only in a child started with the admin opt-in; an attested tier's wire
// is scoped verbs only. The scope-claim generations (v1 plain, v2 MAC'd) are
// defined on Scope; each child verifies claims with its own key and clock.
package dbproto

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
)

// Value is one tagged language value on the wire. Exactly one pointer is
// non-nil, so a zero value (0, "", false) still encodes: the pointer, not the
// zero, carries presence.
type Value struct {
	I *int64  `json:"i,omitempty"`
	S *string `json:"s,omitempty"`
	A *string `json:"a,omitempty"`
	B *bool   `json:"b,omitempty"`
}

// UnmarshalJSON enforces the codec contract at the boundary: exactly one of
// i/s/a/b must be present. A multi-pointer value would otherwise be decoded
// lossily (the I > S > A > B priority silently drops the rest), and a
// zero-pointer value would be an undecodable tagged value. Both are protocol
// errors, refused rather than stored or guessed at.
func (w *Value) UnmarshalJSON(data []byte) error {
	type plain Value
	var p plain
	if err := json.Unmarshal(data, &p); err != nil {
		return err
	}
	n := 0
	if p.I != nil {
		n++
	}
	if p.S != nil {
		n++
	}
	if p.A != nil {
		n++
	}
	if p.B != nil {
		n++
	}
	if n != 1 {
		return fmt.Errorf("wire value must have exactly one of i/s/a/b, got %d", n)
	}
	*w = Value(p)
	return nil
}

// NewInt, NewString, NewAtom, and NewBool build the tagged shapes. They are
// constructors, not converters: the caller owns the language-side typing.
func NewInt(n int64) Value     { return Value{I: &n} }
func NewString(s string) Value { return Value{S: &s} }
func NewAtom(s string) Value   { return Value{A: &s} }
func NewBool(b bool) Value     { return Value{B: &b} }

// Scope is the scope filter a scoped verb carries. Owner and School are bare
// ids (the interpreter's ScopeValue fields); ExpiresAt is the scope lifetime.
//
// Version selects the wire generation (TR-3). v1 (Version 0/1) is the plain
// local trusted-consumer claim and carries the caller-supplied `Now`; it is
// accepted ONLY in a declared local tier. v2 (Version 2) carries a scope/v1
// MAC and `ScopeID`, has NO `Now`, and is the only claim an attested tier
// accepts. The child verifies the MAC before building any predicate and stamps
// liveness with its own clock.
type Scope struct {
	Version   int    `json:"version,omitempty"`
	Kind      string `json:"kind"`
	Owner     string `json:"owner,omitempty"`
	School    string `json:"school,omitempty"`
	Write     bool   `json:"write,omitempty"`
	ExpiresAt int64  `json:"expires_at,omitempty"`
	Now       int64  `json:"now,omitempty"`      // v1 only
	ScopeID   string `json:"scope_id,omitempty"` // v2 only
	MAC       string `json:"mac,omitempty"`      // v2 only
}

// Row is one row on the wire: the same Fields map the interpreter's RowValue
// carries, including id/owner/school.
type Row struct {
	Fields map[string]Value `json:"fields"`
}

// Request is one framed request. Trace is a child-side diagnostic hook (it
// makes a child echo the SQL it generated); the interpreter never sets it and
// never receives SQL.
type Request struct {
	ID    int64            `json:"id"`
	Op    string           `json:"op"`
	Scope *Scope           `json:"scope,omitempty"`
	RowID int64            `json:"row_id,omitempty"`
	Row   map[string]Value `json:"row,omitempty"`
	Trace bool             `json:"trace,omitempty"`
	// Field names the row column a scoped aggregate folds (IT-3). It is a
	// field NAME, never SQL: the child folds typed values in Go.
	Field string `json:"field,omitempty"`
	// Since is the lower time bound (epoch millis) for a scoped rows_since
	// (R2), bound against the created_at column, never interpolated.
	Since int64 `json:"since,omitempty"`
}

// Response is one framed response. OK=false carries Error; a scoped
// aggregate's Empty and BadField are value-shaped facts sent with OK=true, so
// the interpreter maps them to LookupError.empty / a fail-closed runtime field
// stop rather than a transport failure.
type Response struct {
	ID     int64  `json:"id"`
	OK     bool   `json:"ok"`
	Error  string `json:"error,omitempty"`
	Row    *Row   `json:"row,omitempty"`
	Rows   []Row  `json:"rows,omitempty"`
	Count  *int64 `json:"count,omitempty"`
	Found  bool   `json:"found,omitempty"`
	Denied bool   `json:"denied,omitempty"`
	SQL    string `json:"sql,omitempty"`
	// IT-3: a scoped aggregate's value. Empty marks a zero-row scope;
	// BadField names the first row whose named field was not an Int. Both are
	// value-shaped, so the response stays OK=true.
	Value    *int64 `json:"value,omitempty"`
	Empty    bool   `json:"empty,omitempty"`
	BadField string `json:"bad_field,omitempty"`
}

// The op names. This is the closed set the interpreter sends and every data
// child dispatches; a child that meets an op outside it answers with
// ErrorUnknownOp. The `*_for` ops carry a verified scope claim; the raw
// `row`/`rows`/`count` ops are unscoped and admin-opt-in only.
const (
	OpRow       = "row"
	OpRows      = "rows"
	OpCount     = "count"
	OpRowsFor   = "rows_for"
	OpRowsSince = "rows_since"
	OpCountFor  = "count_for"
	OpRowFor    = "row_for"
	OpUpdateFor = "update_for"
	OpInsertFor = "insert_for"
	OpDeleteFor = "delete_for"
	OpSumFor    = "sum_for"
	OpAvgFor    = "avg_for"
	OpMinFor    = "min_for"
	OpMaxFor    = "max_for"
	OpHealth    = "health"
	OpClose     = "close"
)

// ErrorFrameTooLong is the answer to a discarded over-limit frame. It carries
// no id (the frame was unreadable); the child keeps serving.
func ErrorFrameTooLong(max int) string {
	return fmt.Sprintf("protocol: frame exceeds %d bytes", max)
}

// ErrorInvalidRequest is the answer to a frame that does not decode as a
// Request.
func ErrorInvalidRequest(err error) string {
	return "protocol: invalid request: " + err.Error()
}

// ErrorUnknownOp is the answer to an op outside the closed set.
func ErrorUnknownOp(op string) string {
	return "protocol: unknown op " + op
}

// ErrorUnscopedOp is the loud protocol error for a raw, unscoped op when the
// child was not started as the trusted consumer. Scoped `*_for` verbs remain
// available; this refusal makes the unscoped surface explicit and opt-in
// rather than a default capability any second consumer can call.
func ErrorUnscopedOp(op string) string {
	return "protocol: op " + op + " is unscoped and requires --admin (trusted consumer only)"
}

// ErrorAttestedRawOp is the attested tier's answer to a raw op: the surface is
// ABSENT there, not merely admin-gated. `--admin` is a local trusted-consumer
// switch, and a flag a second consumer can pass is not attestation (Q16).
func ErrorAttestedRawOp(op string) string {
	return "protocol: op " + op + " is absent from the attested wire (raw ops are local --admin only; Q16)"
}

// MaxFrameBytes bounds one accepted request frame. It is deliberately far
// below the reader's internal buffers: an oversized frame is a recoverable
// protocol error (a response, then the child keeps serving), never a reason to
// exit and never an unbounded allocation.
const MaxFrameBytes = 1 << 20

// ReadFrame reads one newline-terminated frame, discarding any frame longer
// than max. tooLong reports a discarded frame; the caller answers with a
// protocol error and continues. A final unterminated frame is returned like a
// terminated one, then the next call reports io.EOF.
func ReadFrame(r *bufio.Reader, max int) (line []byte, tooLong bool, err error) {
	buf := make([]byte, 0, 64<<10)
	for {
		frag, rerr := r.ReadSlice('\n')
		if !tooLong {
			if len(buf)+len(frag) > max+1 { // +1 is the terminating newline
				tooLong = true
				buf = nil
			} else {
				buf = append(buf, frag...)
			}
		}
		switch rerr {
		case nil:
			if tooLong {
				return nil, true, nil
			}
			buf = TrimFrameNewline(buf)
			return buf, false, nil
		case bufio.ErrBufferFull:
			continue
		case io.EOF:
			if tooLong {
				return nil, true, nil
			}
			if len(buf) == 0 {
				return nil, false, io.EOF
			}
			buf = TrimFrameNewline(buf)
			return buf, false, nil
		default:
			return nil, false, rerr
		}
	}
}

// TrimFrameNewline strips the frame's terminating \n (and a \r, so a
// stray CRLF peer decodes like an LF one).
func TrimFrameNewline(buf []byte) []byte {
	if len(buf) > 0 && buf[len(buf)-1] == '\n' {
		buf = buf[:len(buf)-1]
	}
	if len(buf) > 0 && buf[len(buf)-1] == '\r' {
		buf = buf[:len(buf)-1]
	}
	return buf
}

// FrameRequest renders one request as one newline-terminated frame: the
// client's half of the framing. The bytes are the request's JSON encoding plus
// '\n' — exactly what the child's ReadFrame accepts.
func FrameRequest(req Request) ([]byte, error) {
	payload, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	return append(payload, '\n'), nil
}
