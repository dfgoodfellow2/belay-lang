package construct

import (
	"crypto/sha256"
	"encoding/hex"
	"sort"
)

// digestDomain separates this hash from any other use of the same source bytes
// (a cache key, an audit pin). Changing the construction below is a deliberate
// digest-version change.
const digestDomain = "belay.construct.digest.v1\x00"

type digestSource struct {
	name string
	src  []byte
}

// Digest returns a deterministic SHA-256 fingerprint of the construction
// inputs: the source set sorted by canonical display name, each source's name
// and exact bytes, and the selected world.
//
// It is deliberately a hash of the INPUTS, not of the resolved tables: two
// loads of the same file set must produce the same digest, a changed byte must
// produce a different one, and the authored order of the source list must not
// matter (MF-3 D-MF-9). The resolved artifact is a function of these bytes, so
// this is the cheap stable pin a future build cache would key on.
func (p *Program) Digest() string {
	if p == nil {
		return ""
	}
	sources := make([]digestSource, 0, len(p.Files))
	for _, f := range p.Files {
		if f == nil {
			continue
		}
		sources = append(sources, digestSource{name: f.Name, src: f.Src})
	}
	sort.Slice(sources, func(i, j int) bool {
		if sources[i].name != sources[j].name {
			return sources[i].name < sources[j].name
		}
		return string(sources[i].src) < string(sources[j].src)
	})

	h := sha256.New()
	h.Write([]byte(digestDomain))
	h.Write([]byte(p.World))
	h.Write([]byte{0})
	for _, s := range sources {
		// Length-prefix the name and the bytes so no concatenation of two
		// different file sets can collide with another.
		writeLenPrefixed(h, []byte(s.name))
		writeLenPrefixed(h, s.src)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// writeLenPrefixed writes an 8-byte big-endian length followed by data. It
// needs no extra import: length is small enough for the standard int width.
func writeLenPrefixed(h interface{ Write([]byte) (int, error) }, data []byte) {
	n := len(data)
	var lenBuf [8]byte
	for i := 0; i < 8; i++ {
		lenBuf[7-i] = byte(n >> (8 * i))
	}
	_, _ = h.Write(lenBuf[:])
	_, _ = h.Write(data)
}
