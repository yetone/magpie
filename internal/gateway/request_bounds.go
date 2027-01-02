package gateway

import (
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/klauspost/compress/zstd"
	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/shelf"
)

// Bound a single body and its read time without limiting how long a client
// may wait for a provider slot or how many streams a team gateway may serve.
//
// The limit is on the decoded body. Codex sends the whole conversation on
// every turn, its screenshots inline as base64, and zstd-compressed to a
// ChatGPT account, which magpie compresses again on the way out: a long
// session that read many images went past 128 MB decoded and got magpie's
// 413 on every retry, while the same turn is a fraction of that on the
// wire (NeoPengZhile, #1422). 512 MB leaves such a session room and still
// bounds what one request may hold in memory.
const (
	defaultBodyLimit   = 512 << 20
	defaultBodyTimeout = 60 * time.Second
)

// codexBodyMost bounds codexBodyLimit on any machine.
const codexBodyMost = 2 << 30

// codexBodyLimit is the decoded limit of a turn on Codex's own backend
// path (CodexPath, the relay, its WebSocket): a sixteenth of what
// magpie's processes may use (bodyRoomSize's memory), defaultBodyLimit at
// least and codexBodyMost at most. Codex keeps every image it generated
// in the conversation, a ~3 MB PNG as ~4 MB of base64 each, and over
// HTTP sends the conversation whole every turn: a session that generated
// and revised images for a while went past 512 MB and got magpie's 413,
// while Codex signed in to OpenAI directly kept going (dallascao on
// Discord). One of Codex's own models is sent on to its sign-in as it
// came, at about four times the body's size in Go heap at its peak; a
// turn for a magpie model is translated, at several times that, and keeps
// defaultBodyLimit (codexBackend). The bound still holds a zstd bomb: no
// body decodes past it.
func codexBodyLimit() int64 {
	codexLimit.Lock()
	defer codexLimit.Unlock()
	if codexLimit.goos != memGOOS || codexLimit.root != memRoot || codexLimit.n == 0 {
		limit, _ := memLimit(memGOOS, memRoot)
		if limit <= 0 && memOwn() {
			limit = proc.MemTotal()
		}
		codexLimit.goos, codexLimit.root = memGOOS, memRoot
		codexLimit.n = min(max(limit/16, defaultBodyLimit), codexBodyMost)
	}
	return codexLimit.n
}

// codexLimit is codexBodyLimit as last read, for the memory it was read
// from (memGOOS and memRoot change only in tests).
var codexLimit struct {
	sync.Mutex
	goos, root string
	n          int64
}

// codexLimitOf is the decoded limit of a request on Codex's own path to
// s: its requestLimits' when set (a test's), else codexBodyLimit.
func (s *Server) codexLimitOf() int64 {
	if s.requestLimits.body > 0 {
		return s.requestLimits.body
	}
	return codexBodyLimit()
}

// bodyLimitOf is s's decoded limit for every other request.
func (s *Server) bodyLimitOf() int64 {
	if s.requestLimits.body > 0 {
		return s.requestLimits.body
	}
	return defaultBodyLimit
}

// prevMost is the most bytes of a conversation r names by its last response
// (previousResponse), the limit r's own body has.
func (s *Server) prevMost(r *http.Request) int64 {
	if strings.HasPrefix(r.URL.Path, CodexPath+"/") {
		return s.codexLimitOf()
	}
	return s.bodyLimitOf()
}

type requestLimits struct {
	body        int64
	readTimeout time.Duration
}

func (s *Server) requestBody(w http.ResponseWriter, r *http.Request, from provider.Protocol) ([]byte, bool) {
	return s.readRequestBody(w, r, from, 0)
}

func (s *Server) readRequestBody(w http.ResponseWriter, r *http.Request, from provider.Protocol, limit int64) ([]byte, bool) {
	limits := s.requestLimits
	if limit > 0 {
		limits.body = limit
	}
	// wait for room before reading: a body waiting is not held (bodyRoom)
	most := limits.body
	if most <= 0 {
		most = defaultBodyLimit
	}
	if n := r.ContentLength; n > 0 && n <= most {
		if err := bodyRoom.take(r.Context(), n); err != nil {
			w.Header().Set("Connection", "close") // its body is left unread
			writeError(w, from, http.StatusServiceUnavailable, err.Error())
			return nil, false
		}
	}
	if n := r.ContentLength; n <= 0 || n >= longRequest || r.Header.Get("Content-Encoding") != "" {
		s.longComes()
	}
	body, status, err := readBoundedRequestBody(w, r, limits)
	if err != nil {
		writeError(w, from, status, err.Error())
		return nil, false
	}
	if err := bodyRoom.take(r.Context(), bodyCost(body)); err != nil {
		writeError(w, from, http.StatusServiceUnavailable, err.Error())
		return nil, false
	}
	s.longRead(len(body))
	holdBody(r.Context(), body)
	// one model, and one of every other field, whoever reads it
	// (body_names.go)
	once, named := onceNamedModel(body)
	if err := jsonNameFits(named); err != nil {
		endHold(body)
		writeError(w, from, http.StatusBadRequest, err.Error())
		return nil, false
	}
	if !sameSlice(once, body) {
		endHold(body)
		holdBody(r.Context(), once)
		return once, true
	}
	return body, true
}

// idleBody renews the socket deadline on wire bytes, including reads made by
// decoder initialization. Decompressed output must not keep a stalled socket alive.
type idleBody struct {
	io.ReadCloser
	controller *http.ResponseController
	idle       time.Duration
	sent       int64 // how long the body says it is, on the wire
	read       int64 // how much of that has been read
	given      int64 // how much was decoded from it, and given on
	// at and made are read and given when more was last asked of the wire:
	// what a decoder holds and hasn't given is then nothing
	at, made int64
}

func (b *idleBody) Read(p []byte) (int, error) {
	if b.given != b.made {
		b.at, b.made = b.read, b.given
	}
	n, err := b.ReadCloser.Read(p)
	b.read += int64(n)
	if n > 0 {
		if e := b.controller.SetReadDeadline(time.Now().Add(b.idle)); e != nil && !errors.Is(e, http.ErrNotSupported) {
			return n, e
		}
	}
	return n, err
}

// errBodyEncoding is a Content-Encoding magpie can't decode.
var errBodyEncoding = errors.New("unsupported Content-Encoding")

// decodedBody reads r.Body through its Content-Encoding: Codex sends its
// bodies zstd, to the ChatGPT backend path and to a custom provider's
// /v1/responses alike (#1223), and other clients gzip. The header is
// dropped once decoded, so nothing after this sees or forwards it.
func decodedBody(r *http.Request) (io.ReadCloser, error) {
	var rd io.ReadCloser = io.NopCloser(r.Body)
	switch enc := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Encoding"))); enc {
	case "", "identity":
	case "zstd":
		d := bodyDecoders.Get().(*zstd.Decoder)
		if err := d.Reset(r.Body); err != nil {
			d.Reset(nil)
			bodyDecoders.Put(d)
			return nil, err
		}
		rd = &pooledZstd{d}
	case "dcz":
		// against a body another magpie sent before (remote_dict.go),
		// only one keptBodyRequests found for this request
		dict := dictOf(r.Context())
		if dict == nil {
			return nil, fmt.Errorf("%w: magpie can't read a %q body; send it as identity, gzip or zstd", errBodyEncoding, enc)
		}
		d, err := dczReader(r.Body, dict)
		if err != nil {
			return nil, err
		}
		rd = d
	case "gzip", "x-gzip":
		g, err := gzip.NewReader(r.Body)
		if err != nil {
			return nil, fmt.Errorf("request body is not gzip: %w", err)
		}
		rd = g
	default:
		return nil, fmt.Errorf("%w: magpie can't read a %q body; send it as identity, gzip or zstd", errBodyEncoding, enc)
	}
	r.Header.Del("Content-Encoding")
	return rd, nil
}

// bodyDecoders keeps zstd decoders between requests' bodies. One made for
// each body (concurrent, the package's default) allocated its window and
// block buffers again every time: 1.7 GB of 9.8 GB allocated in 10 minutes
// of three Codex sessions' turns (procmem heap profile). One decodes in
// step with its reader, as the body is read through to its end anyway, and
// is let go with the pool's other idle ones by the garbage collector.
var bodyDecoders = sync.Pool{New: func() any {
	d, err := zstd.NewReader(nil, zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxMemory(defaultBodyLimit))
	if err != nil {
		panic(err) // only for options it doesn't know
	}
	return d
}}

// pooledZstd is a body read through a pooled decoder, which goes back to
// the pool at Close; a read after it can't reach the decoder.
type pooledZstd struct{ d *zstd.Decoder }

func (z *pooledZstd) Read(p []byte) (int, error) {
	if z.d == nil {
		return 0, net.ErrClosed
	}
	return z.d.Read(p)
}

func (z *pooledZstd) Close() error {
	if z.d != nil {
		z.d.Reset(nil)
		bodyDecoders.Put(z.d)
		z.d = nil
	}
	return nil
}

// Read one bounded body, decoded; callers choose their protocol's error
// envelope. The limit holds for the decoded bytes too.
func readBoundedRequestBody(w http.ResponseWriter, r *http.Request, limits requestLimits) ([]byte, int, error) {
	controller := http.NewResponseController(w)
	reject := func(status int, err error) ([]byte, int, error) {
		// Do not let net/http drain a rejected body from a stalled client.
		w.Header().Set("Connection", "close")
		controller.SetReadDeadline(time.Now())
		if r.Body != nil {
			r.Body.Close()
		}
		controller.SetReadDeadline(time.Time{})
		return nil, status, err
	}
	if limits.body <= 0 {
		limits.body = defaultBodyLimit
	}
	if limits.readTimeout <= 0 {
		limits.readTimeout = defaultBodyTimeout
	}
	if r.ContentLength > limits.body {
		return reject(http.StatusRequestEntityTooLarge, overLimit(limits.body))
	}
	if err := controller.SetReadDeadline(time.Now().Add(limits.readTimeout)); err != nil && !errors.Is(err, http.ErrNotSupported) {
		return reject(http.StatusInternalServerError, errors.New("could not set request body deadline"))
	}
	defer controller.SetReadDeadline(time.Time{})
	readFailure := func(err error) ([]byte, int, error) {
		var timeout net.Error
		if errors.As(err, &timeout) && timeout.Timeout() {
			return reject(http.StatusRequestTimeout, errors.New("request body read timed out"+bodyStalledSaid(r, limits.readTimeout)))
		}
		return reject(http.StatusBadRequest, err)
	}
	// the wire length is the body's length only when it is sent as it is
	declared := r.ContentLength
	if enc := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Encoding"))); enc != "" && enc != "identity" {
		declared = -1
	}
	original := r.Body
	wire := &idleBody{ReadCloser: original, controller: controller, idle: limits.readTimeout, sent: r.ContentLength}
	r.Body = wire
	defer func() { r.Body = original }()
	rd, err := decodedBody(r)
	if errors.Is(err, errBodyEncoding) {
		return reject(http.StatusUnsupportedMediaType, err)
	}
	if err != nil {
		return readFailure(err)
	}
	defer rd.Close()
	// Limit decoded bytes as well.
	var body []byte
	if b, ok := original.(socketPostBody); ok && declared >= 0 {
		body = b.Next(b.Len())
	} else if declared < 0 && r.ContentLength > 0 {
		body, err = readDecoded(io.LimitReader(rd, limits.body+1), wire, limits.body+1)
	} else {
		body, err = readSized(io.LimitReader(rd, limits.body+1), declared)
	}
	if int64(len(body)) > limits.body {
		return reject(http.StatusRequestEntityTooLarge, overLimit(limits.body))
	}
	if err != nil {
		return readFailure(err)
	}
	// text that isn't, as U+FFFD, before anything routes or forwards it
	// (textBody, laincatx on X)
	body = textBody(r.Header, body)
	if err := tooManyValues(body, valuesMostOf(r)); err != nil {
		return reject(http.StatusRequestEntityTooLarge, err)
	}
	return body, 0, nil
}

// sizedReadFirst is the most readSized sets aside before a byte has come,
// and sizedReadShare how many times what has come it sets aside after that:
// a client that says more than it sends makes magpie hold no more.
const (
	sizedReadFirst = 1 << 20
	sizedReadShare = 4
)

// bodyChunkSize is the piece a body without a length it can be held to is
// read in; bodyChunksKept of them a read goes back to bodyChunks, so a
// rare huge body doesn't keep its size pooled.
const (
	bodyChunkSize  = 64 << 10
	bodyChunksKept = 64
)

var bodyChunks = shelf.Of[[]byte]{New: func() *[]byte {
	bodyChunksMade.Add(1)
	b := make([]byte, bodyChunkSize)
	return &b
}}

// bodyChunksMade counts the chunks bodyChunks has made. Two collections
// empty the shelf, and a read after them makes its chunks again: a test
// tells those refills from the body's copies by it (#9746).
var bodyChunksMade atomic.Uint64

// readDecoded reads to its end what is decoded from wire, and comes to most
// bytes at most. A compressed body says its length on the wire only, and how
// far it has shrunk so far tells the rest within a few percent: agents'
// conversations are alike from end to end. It is given that room as a body
// that says its own length is (readChunked), and copied into less when the
// room was an eighth too much.
func readDecoded(r io.Reader, wire *idleBody, most int64) ([]byte, error) {
	b, err := readChunked(r, func(came int64) int64 {
		wire.given = came
		return min(wire.whole(), most)
	})
	if cap(b)-len(b) > len(b)/8 {
		b = append(make([]byte, 0, len(b)), b...)
	}
	return b, err
}

// whole is how long the body is likely to be once it is all decoded, and a
// little more, for a guess too small costs a copy. It is 0 until a
// sizedReadShare-th of the wire's bytes have come, so it is never more than
// about that many times what was decoded, and for a body of sizedReadFirst or
// less, which goes through the chunks to its end.
func (b *idleBody) whole() int64 {
	if b.at*sizedReadShare < b.sent || b.at >= b.sent {
		return 0
	}
	n := float64(b.made) * float64(b.sent) / float64(b.at)
	if n <= sizedReadFirst {
		return 0
	}
	return int64(n + n/64)
}

// readChunked reads r to its end into pooled chunks, then copies them once
// into a slice of what came. whole says how long the body is once came bytes
// of it have been read, 0 when that isn't known yet: the rest is then read
// where it stays. A 4 MB body held in chunks to its end was held twice, and
// the chunks stay in the pool after it.
func readChunked(r io.Reader, whole func(came int64) int64) ([]byte, error) {
	var room [32]*[]byte
	chunks := room[:0]
	n := 0 // bytes in the last chunk
	var err error
	for err == nil {
		c := bodyChunks.Get()
		chunks = append(chunks, c)
		for n = 0; n < len(*c) && err == nil; {
			var k int
			k, err = r.Read((*c)[n:])
			n += k
		}
		if err == nil {
			came := len(chunks) * bodyChunkSize
			if n := whole(int64(came)); n > int64(came) {
				return readRest(r, joinChunks(make([]byte, n), chunks)[:came])
			}
		}
	}
	out := joinChunks(make([]byte, (len(chunks)-1)*bodyChunkSize+n), chunks)
	if err == io.EOF {
		err = nil
	}
	return out, err
}

// joinChunks copies chunks into out, as much of them as it holds, and gives
// them back to the pool.
func joinChunks(out []byte, chunks []*[]byte) []byte {
	at := 0
	for i, c := range chunks {
		at += copy(out[at:], *c)
		if i < bodyChunksKept {
			bodyChunks.Put(c)
		}
	}
	return out
}

// readSized reads r to its end into a slice of the body's own size: an
// agent sends its whole conversation, ~1 MB or more, on every turn
// (yg6888 on X: ~1 GB). A body declared at sizedReadFirst or less is read
// into a slice the size it declared. Any other (larger, or with no length
// it can be held to) is read into pooled chunks, which go back to the pool,
// and copied once into a slice of what came, or of the declared length once
// a quarter of it has come (readDecoded does so for a compressed one):
// io.ReadAll grew one slice and copied it at each step, ~3 times a 2 MB
// body allocated, and a doubling up to a large declared length 1.5 to 2.6
// times. Content-Length is not trusted for the allocation: a body shorter
// than it said is held at no more than sizedReadShare times what it sent,
// and one longer reads on, as io.ReadAll would. The error is io.ReadAll's:
// nil at io.EOF.
func readSized(r io.Reader, declared int64) ([]byte, error) {
	if declared <= 0 || declared > sizedReadFirst {
		return readChunked(r, func(came int64) int64 {
			if came*sizedReadShare < declared {
				return 0
			}
			return declared
		})
	}
	return readRest(r, make([]byte, 0, declared))
}

// readRest reads r to its end onto b, in the room b has when it is enough.
func readRest(r io.Reader, b []byte) ([]byte, error) {
	for {
		if len(b) == cap(b) {
			// all it said has come: look for its end before growing
			var probe [512]byte
			n, err := r.Read(probe[:])
			if n > 0 {
				b = append(b, probe[:n]...)
			}
			if err == io.EOF {
				return b, nil
			}
			if err != nil {
				return b, err
			}
			continue
		}
		n, err := r.Read(b[len(b):cap(b)])
		b = b[:len(b)+n]
		if err == io.EOF {
			return b, nil
		}
		if err != nil {
			return b, err
		}
	}
}

// overLimit says a body is over magpie's own limit, and that it is
// magpie's, not the provider's: an agent shows the message as it comes,
// and a bare "Payload Too Large" read as the model's or the vendor's
// (#1422). writeError adds what to do about it.
func overLimit(limit int64) error {
	return fmt.Errorf("request body is over magpie's gateway limit of %s (decoded); the provider was not asked", sizeWord(limit))
}

// sizeWord is a byte count in MB, or in KB or bytes when it is smaller,
// for limits set low (a test's, a route's own).
func sizeWord(n int64) string {
	switch {
	case n >= 1<<20 && n%(1<<20) == 0:
		return fmt.Sprintf("%d MB", n>>20)
	case n >= 1<<10 && n%(1<<10) == 0:
		return fmt.Sprintf("%d KB", n>>10)
	}
	return fmt.Sprintf("%d bytes", n)
}
