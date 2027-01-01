package gateway

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"runtime"
	"testing"

	"github.com/klauspost/compress/zstd"
)

// packings are the ways an agent compresses a body: Codex streams zstd,
// which doesn't say how long the body is.
var packings = []struct {
	name, encoding string
	pack           func(t *testing.T, body []byte) []byte
}{
	{"zstd streamed", "zstd", func(t *testing.T, body []byte) []byte {
		var out bytes.Buffer
		w, err := zstd.NewWriter(&out)
		if err != nil {
			t.Fatal(err)
		}
		w.Write(body)
		w.Close()
		return out.Bytes()
	}},
	{"zstd at once", "zstd", func(t *testing.T, body []byte) []byte {
		w, err := zstd.NewWriter(nil)
		if err != nil {
			t.Fatal(err)
		}
		defer w.Close()
		return w.EncodeAll(body, nil)
	}},
	{"gzip", "gzip", func(t *testing.T, body []byte) []byte {
		var out bytes.Buffer
		w := gzip.NewWriter(&out)
		w.Write(body)
		w.Close()
		return out.Bytes()
	}},
}

// bodyOfParts is a request's body whose text is each part's bytes: a plain part
// compresses to next to nothing, any other to about half.
func bodyOfParts(parts ...bodyPart) []byte {
	rnd := rand.New(rand.NewPCG(1, 2))
	b := []byte(`{"model":"m","input":"`)
	for _, p := range parts {
		if p.plain {
			b = append(b, bytes.Repeat([]byte("look again "), p.size/11)...)
			continue
		}
		for range p.size / 16 {
			b = fmt.Appendf(b, "%016x", rnd.Uint64())
		}
	}
	return append(b, `"}`...)
}

type bodyPart struct {
	size  int
	plain bool
}

// readPacked reads wire as the body of a request, and how many chunks it
// made for that, none being kept from before.
func readPacked(wire []byte, encoding string, limits requestLimits) (got []byte, status int, chunks uint64) {
	r := httptest.NewRequest("POST", "/v1/responses", bytes.NewReader(wire))
	r.Header.Set("Content-Encoding", encoding)
	// the pool's chunks are taken out, till it makes one
	for made := bodyChunksMade.Load(); bodyChunksMade.Load() == made; {
		bodyChunks.Get()
	}
	made := bodyChunksMade.Load()
	got, status, _ = readBoundedRequestBody(httptest.NewRecorder(), r, limits)
	return got, status, uint64(bodyChunksMade.Load() - made)
}

// A long compressed body is read into place once a quarter of it has come,
// as an uncompressed one is: not all into chunks and then once more.
func TestLongCompressedBodyReadWhereItStays(t *testing.T) {
	sent := bodyOfParts(bodyPart{size: 4*sizedReadFirst + 64<<10})
	for _, p := range packings {
		t.Run(p.name, func(t *testing.T) {
			got, status, chunks := readPacked(p.pack(t, sent), p.encoding, requestLimits{})
			if status != 0 || !bytes.Equal(got, sent) {
				t.Fatalf("status %d, read %d bytes of %d", status, len(got), len(sent))
			}
			if most := uint64(len(sent) / 2 / bodyChunkSize); chunks > most {
				t.Errorf("read through %d chunks, want %d at most", chunks, most)
			}
			if cap(got) > len(got)+len(got)/8 {
				t.Errorf("%d bytes set aside for %d", cap(got), len(got))
			}
		})
	}
}

// How long a compressed body is can only be guessed: one guessed wrong is
// read whole all the same, and keeps no more room than it needs.
func TestCompressedBodyGuessedWrong(t *testing.T) {
	const mb = 1 << 20
	for _, c := range []struct {
		name  string
		parts []bodyPart
	}{
		{"too long", []bodyPart{{size: 1 * mb}, {size: 12 * mb, plain: true}, {size: 1 * mb}}},
		{"too long, plain first", []bodyPart{{size: 12 * mb, plain: true}, {size: 2 * mb}}},
		{"too short", []bodyPart{{size: 2 * mb}, {size: 6 * mb, plain: true}}},
		{"short", []bodyPart{{size: 600 << 10}}},
		{"of no more than a chunk", []bodyPart{{size: 30 << 10}}},
	} {
		for _, p := range packings {
			t.Run(c.name+"/"+p.name, func(t *testing.T) {
				sent := bodyOfParts(c.parts...)
				got, status, chunks := readPacked(p.pack(t, sent), p.encoding, requestLimits{})
				if status != 0 || !bytes.Equal(got, sent) {
					t.Fatalf("status %d, read %d bytes of %d", status, len(got), len(sent))
				}
				if cap(got) > len(got)+len(got)/8 {
					t.Errorf("%d bytes set aside for %d", cap(got), len(got))
				}
				if n := uint64(len(sent)/bodyChunkSize + 1); len(sent) < sizedReadFirst && (chunks != n || cap(got) != len(got)) {
					t.Errorf("a short one read through %d chunks, want %d, into %d bytes for %d", chunks, n, cap(got), len(got))
				}
			})
		}
	}
}

// One cut off, or longer than is let in, is refused as before.
func TestCompressedBodyRefused(t *testing.T) {
	sent := bodyOfParts(bodyPart{size: 4 << 20})
	for _, p := range packings {
		t.Run(p.name, func(t *testing.T) {
			wire := p.pack(t, sent)
			if got, status, _ := readPacked(wire[:len(wire)*2/3], p.encoding, requestLimits{}); status != http.StatusBadRequest {
				t.Errorf("cut off: status %d, %d bytes", status, len(got))
			}
			if got, status, _ := readPacked(wire, p.encoding, requestLimits{body: 3 << 20}); status != http.StatusRequestEntityTooLarge {
				t.Errorf("too long: status %d, %d bytes", status, len(got))
			}
			if got, status, _ := readPacked(wire, p.encoding, requestLimits{body: int64(len(sent))}); status != 0 || !bytes.Equal(got, sent) {
				t.Errorf("as long as is let in: status %d, %d bytes", status, len(got))
			}
		})
	}
}

// What a compressed body is guessed to be is held to what has come of it.
func TestCompressedBodyGuess(t *testing.T) {
	const mb = 1 << 20
	for _, c := range []struct {
		sent, at, made int64
		least, most    int64
	}{
		{4 * mb, 1*mb - 1, 8 * mb, 0, 0},
		{4 * mb, 1 * mb, 8 * mb, 32*mb + mb/4, 33 * mb}, // a little more than it says
		{4 * mb, 2 * mb, 8 * mb, 16*mb + mb/8, 17 * mb},
		{4 * mb, 4 * mb, 8 * mb, 0, 0},
		{mb / 4, mb / 8, mb / 2, 0, 0}, // not a long one
		{mb / 4, mb / 8, mb, 2 * mb, 3 * mb},
		{0, 0, 0, 0, 0},
		{-1, 1 * mb, 8 * mb, 0, 0},
	} {
		b := &idleBody{sent: c.sent, at: c.at, made: c.made}
		if n := b.whole(); n < c.least || n > c.most {
			t.Errorf("%d of %d gave %d: guessed %d, want %d to %d", c.at, c.sent, c.made, n, c.least, c.most)
		}
	}
}

// However long one is guessed to be, no more is set aside than is let in.
func TestCompressedBodyOverTheLimitSetsAsideNoMore(t *testing.T) {
	if inOwnProcess(t) {
		return
	}
	// half of it compresses to nothing, so the wire's length is let in
	var parts []bodyPart
	for range 16 {
		parts = append(parts, bodyPart{size: 1 << 20}, bodyPart{size: 1 << 20, plain: true})
	}
	sent := bodyOfParts(parts...)
	const limit = 12 << 20 // more than a quarter of it
	for _, p := range packings {
		t.Run(p.name, func(t *testing.T) {
			wire := p.pack(t, sent)
			// a sync.Pool may have lost its decoder (under -race it drops one
			// in four on purpose), and a new one is 8 MB: the least of a few
			made := uint64(math.MaxUint64)
			for range 4 {
				var before, after runtime.MemStats
				runtime.ReadMemStats(&before)
				_, status, chunks := readPacked(wire, p.encoding, requestLimits{body: limit})
				runtime.ReadMemStats(&after)
				if status != http.StatusRequestEntityTooLarge || chunks == 0 {
					t.Fatalf("status %d, read through %d chunks", status, chunks)
				}
				made = min(made, after.TotalAlloc-before.TotalAlloc)
			}
			// the limit, what came in chunks before the guess, and some more
			most := uint64(limit + len(sent)/sizedReadShare + 4<<20)
			if made > most && !raceOn {
				t.Errorf("%s made for a limit of %s, want %s at most", mb(int(made)), mb(limit), mb(int(most)))
			}
		})
	}
}

// The guess goes by what the decoder had read when it had given on all of it:
// what it reads after that is counted once something of it has come.
func TestCompressedBodyMarks(t *testing.T) {
	const mb = 1 << 20
	wire := &idleBody{
		ReadCloser: io.NopCloser(bytes.NewReader(make([]byte, 4*mb))),
		controller: http.NewResponseController(httptest.NewRecorder()),
		sent:       4 * mb,
	}
	for _, c := range []struct{ given, at, made int64 }{
		{0, 0, 0},
		{3 * mb, 1 * mb, 3 * mb},
		{3 * mb, 1 * mb, 3 * mb},
		{10 * mb, 3 * mb, 10 * mb},
	} {
		wire.given = c.given
		if _, err := io.ReadFull(wire, make([]byte, mb)); err != nil {
			t.Fatal(err)
		}
		if wire.at != c.at || wire.made != c.made {
			t.Errorf("%d given on: %d marked as made of %d, want %d of %d", c.given, wire.made, wire.at, c.made, c.at)
		}
	}
}
