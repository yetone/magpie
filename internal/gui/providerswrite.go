package gui

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"io"
	"net/http"
	"sync"
)

// providersNull is how a providersJSON with no providers begins:
// Providers is its first field.
const providersNull = `{"providers":null`

// presetsNull is what follows it with no presets: Presets is its second
// field.
const presetsNull = `,"presets":null`

// providersOut is the buffer each answer is written through, kept for the
// next poll: a new one was 32 KB of each poll's allocations.
var providersOut = sync.Pool{New: func() any { return bufio.NewWriterSize(nil, 32<<10) }}

// writeProvidersJSON writes s to rw as writeJSON does, each provider's row
// encoded alone. Encoding the answer whole grew a buffer to its size each
// poll: 27 MB of what forty polls of the Providers page allocated with
// real accounts.
//
// It returns the encodedSum of what keepProviders keeps of s, taken from
// the same encoding: a row kept as it is is summed as it is written, and
// only one with headers, a proxy or an extra body is encoded again
// without them. Encoding the kept list again only to sum it was 37 MB of
// what forty polls allocated.
func writeProvidersJSON(rw http.ResponseWriter, s providersJSON) ([32]byte, bool) {
	rows, presets := s.Providers, s.Presets
	// the rows and presets taken out first: keptProviders copies each row
	// it is given, and the copy was thrown away at once, a providerJSON a
	// row every poll
	s.Providers, s.Presets = nil, nil
	f := keptProviders(s)
	f.Providers.Providers, f.Providers.Presets = nil, nil
	tail, err := json.Marshal(s)
	keptTail, kerr := json.Marshal(f)
	v, _ := json.Marshal(Version)
	keptHead := `{"version":` + string(v) + `,"providers":` + providersNull
	if rows == nil || presets == nil || err != nil || kerr != nil ||
		!bytes.HasPrefix(tail, []byte(providersNull+presetsNull)) || !bytes.HasPrefix(keptTail, []byte(keptHead+presetsNull)) {
		s.Providers, s.Presets = rows, presets
		writeJSON(rw, s)
		sum, err := encodedSum(keptProviders(s))
		return sum, err == nil
	}
	rw.Header().Set("Content-Type", "application/json")
	out := providersOut.Get().(*bufio.Writer)
	out.Reset(rw)
	defer func() {
		out.Flush()
		out.Reset(nil)
		providersOut.Put(out)
	}()
	h := sha256.New()
	_, _ = out.WriteString(`{"providers":[`)
	h.Write([]byte(keptHead[:len(keptHead)-len("null")] + "["))
	enc := json.NewEncoder(lineless{out})
	both := json.NewEncoder(lineless{io.MultiWriter(out, h)})
	kept := json.NewEncoder(lineless{h})
	var k providerJSON
	for i := range rows {
		if i > 0 {
			_ = out.WriteByte(',')
			h.Write([]byte{','})
		}
		// a pointer, so a method on *T is used as it is in the slice
		if keepsAllOf(&rows[i]) {
			if both.Encode(&rows[i]) != nil {
				return [32]byte{}, false
			}
			continue
		}
		if enc.Encode(&rows[i]) != nil {
			return [32]byte{}, false
		}
		// one copy for every row that needs one: taken to the encoder, each
		// row's own was a heap copy of the whole row
		k = keptProvider(rows[i])
		if kept.Encode(&k) != nil {
			return [32]byte{}, false
		}
	}
	// the presets, kept as they are, each encoded alone into both: the
	// list whole was most of the answer (48 KB of 49 with a dozen
	// providers), encoded twice a poll, into the answer and the kept
	// copy, each into a buffer grown to its size
	_, _ = out.WriteString(`],"presets":[`)
	h.Write([]byte(`],"presets":[`))
	for i := range presets {
		if i > 0 {
			_ = out.WriteByte(',')
			h.Write([]byte{','})
		}
		if both.Encode(&presets[i]) != nil {
			return [32]byte{}, false
		}
	}
	_ = out.WriteByte(']')
	_, _ = out.Write(tail[len(providersNull)+len(presetsNull):])
	_ = out.WriteByte('\n')
	h.Write([]byte{']'})
	h.Write(keptTail[len(keptHead)+len(presetsNull):])
	h.Write([]byte{'\n'})
	return [32]byte(h.Sum(nil)), true
}
