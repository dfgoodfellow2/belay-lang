package secretsstore

import (
	"bytes"
	"testing"
)

// TestEncodeDecodeRoundTrip is the encode/decode symmetry instrument: it
// builds a store in memory, encodes it, decodes the bytes, and asserts every
// field matches field-by-field. Zero entries and N entries, both ways. If
// this fails in memory, the bug is in encode/decode symmetry — not in the
// file-write path (temp+rename) or a stale read.
func TestEncodeDecodeRoundTrip(t *testing.T) {
	t.Run("zero entries", func(t *testing.T) {
		in := &store{
			salt:        bytes.Repeat([]byte{0xA5}, saltLen),
			canaryNonce: bytes.Repeat([]byte{0x5A}, nonceLen),
			canaryCT:    bytes.Repeat([]byte{0xC3}, canaryPlainLen+16),
			entries:     map[string]entry{},
		}
		out := roundTrip(t, in)
		assertHeaderEqual(t, in, out)
		if len(out.entries) != 0 {
			t.Fatalf("decoded %d entries, want 0", len(out.entries))
		}
	})

	t.Run("three entries", func(t *testing.T) {
		in := &store{
			salt:        bytes.Repeat([]byte{0xA5}, saltLen),
			canaryNonce: bytes.Repeat([]byte{0x5A}, nonceLen),
			canaryCT:    bytes.Repeat([]byte{0xC3}, canaryPlainLen+16),
			entries: map[string]entry{
				"api-key":     {nonce: bytes.Repeat([]byte{0x01}, nonceLen), ct: bytes.Repeat([]byte{0x11}, 40)},
				"db-password": {nonce: bytes.Repeat([]byte{0x02}, nonceLen), ct: bytes.Repeat([]byte{0x22}, 17)},
				"z-token":     {nonce: bytes.Repeat([]byte{0x03}, nonceLen), ct: bytes.Repeat([]byte{0x33}, 48)},
			},
		}
		out := roundTrip(t, in)
		assertHeaderEqual(t, in, out)
		if len(out.entries) != len(in.entries) {
			t.Fatalf("decoded %d entries, want %d", len(out.entries), len(in.entries))
		}
		for name, want := range in.entries {
			got, ok := out.entries[name]
			if !ok {
				t.Fatalf("entry %q missing from the decoded store", name)
			}
			if !bytes.Equal(got.nonce, want.nonce) {
				t.Fatalf("entry %q nonce = %x, want %x", name, got.nonce, want.nonce)
			}
			if !bytes.Equal(got.ct, want.ct) {
				t.Fatalf("entry %q ct = %x, want %x", name, got.ct, want.ct)
			}
		}
	})
}

// roundTrip encodes s, decodes the bytes back, and fails the test on any
// decode error with the exact byte layout at hand.
func roundTrip(t *testing.T, s *store) *store {
	t.Helper()
	data := encode(s)
	out, err := decode(data)
	if err != nil {
		t.Fatalf("decode(encode(store)) failed: %v\nfirst 48 bytes: %x", err, data[:min(48, len(data))])
	}
	return out
}

// assertHeaderEqual compares the fixed-size header fields field-by-field.
func assertHeaderEqual(t *testing.T, in, out *store) {
	t.Helper()
	if !bytes.Equal(out.salt, in.salt) {
		t.Fatalf("salt = %x, want %x", out.salt, in.salt)
	}
	if !bytes.Equal(out.canaryNonce, in.canaryNonce) {
		t.Fatalf("canary nonce = %x, want %x", out.canaryNonce, in.canaryNonce)
	}
	if !bytes.Equal(out.canaryCT, in.canaryCT) {
		t.Fatalf("canary ct = %x, want %x", out.canaryCT, in.canaryCT)
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
