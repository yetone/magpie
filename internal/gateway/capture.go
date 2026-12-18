package gateway

import (
	"io"
	"net/http"
	"os"
	"sync"
	"unsafe"

	"github.com/yetone/magpie/internal/redact"
	"github.com/yetone/magpie/internal/usage"
)

// Recent-call bodies are diagnostics, not an unbounded traffic log. Keeping the
// first 256 KiB is enough to inspect ordinary prompts and responses while
// preventing images or long streams from multiplying into tens of MiB across
// 40 calls.
const callBodyLimit = 256 << 10

// wholeBodyLimit asks a spool for every byte it is given, for a body the OTLP
// export wants uncut (#538).
const wholeBodyLimit = -1

// capturedBody is a reply's first callBodyLimit bytes. They are written
// into pages from a pool and joined once, into a string of their size,
// when text asks for them; the pages then go back. A buffer doubled from
// 4 KiB to the limit allocated ~510 KiB for a long reply on its way to the
// 256 KiB it kept, and a short reply's text was copied out of it again
// (BenchmarkScratchLongStream).
type capturedBody struct {
	pages [callBodyLimit / capturePage]*[capturePage]byte
	n     int
	// joined: what text gave, the first n bytes; the pages are back in
	// the pool once it is
	joined    string
	released  bool
	truncated bool
}

const capturePage = 32 << 10

var capturePages = sync.Pool{New: func() any { return new([capturePage]byte) }}

func (c *capturedBody) add(p []byte) {
	if c.n >= callBodyLimit {
		c.truncated = c.truncated || len(p) > 0
		return
	}
	if len(p) > callBodyLimit-c.n {
		p, c.truncated = p[:callBodyLimit-c.n], true
	}
	if len(p) == 0 {
		return
	}
	if c.released {
		// added to after text: on from a copy of what it gave, which
		// stays as it was
		was := c.joined
		c.n, c.released = 0, false
		c.fill(unsafe.Slice(unsafe.StringData(was), len(was)))
	}
	c.fill(p)
}

func (c *capturedBody) fill(p []byte) {
	for len(p) > 0 {
		pg, off := c.n/capturePage, c.n%capturePage
		if off == 0 {
			c.pages[pg] = capturePages.Get().(*[capturePage]byte)
		}
		k := copy(c.pages[pg][off:], p)
		c.n += k
		p = p[k:]
	}
}

// bytes is what was captured, to read only.
func (c *capturedBody) bytes() []byte {
	t := c.text()
	return unsafe.Slice(unsafe.StringData(t), len(t))
}

// text is what was captured, joined once; the pages go back to the pool.
func (c *capturedBody) text() string {
	if c.released || c.n == 0 {
		return c.joined
	}
	b := make([]byte, c.n)
	for i := 0; i*capturePage < c.n; i++ {
		copy(b[i*capturePage:], c.pages[i][:min(capturePage, c.n-i*capturePage)])
		capturePages.Put(c.pages[i])
		c.pages[i] = nil
	}
	c.joined, c.released = unsafe.String(unsafe.SliceData(b), len(b)), true
	return c.joined
}

// captureRequestBody is a request's first callBodyLimit bytes, copied once:
// through a capturedBody it was copied into a buffer and then again into
// its string, 512 KiB for every request of 256 KiB or more.
func captureRequestBody(p []byte) (string, bool) {
	return string(p[:min(len(p), callBodyLimit)]), len(p) > callBodyLimit
}

// keptRequestBody is captureRequestBody, sharing the bytes of a body
// that fits whole instead of copying them: a request's body is never
// written over once read (each change to it is made in a copy), and
// Recent calls kept the copy as long as it would keep the body. One with
// much more room behind it than it uses is copied, so the room isn't
// kept with it.
func keptRequestBody(p []byte) (string, bool) {
	if len(p) == 0 || len(p) > callBodyLimit || cap(p)-len(p) > len(p)/8 {
		return captureRequestBody(p)
	}
	return unsafe.String(unsafe.SliceData(p), len(p)), false
}

// keptRequestBody is the package's keptRequestBody, sharing a cut body's
// first callBodyLimit bytes with a call in the Recent-calls ring that
// began the same way. A conversation's next request repeats the one
// before with a turn added (maskrec's blocks), so once its body passed
// 256 KiB every call of it kept the same 256 KiB anew: the ring held up
// to 40 copies of one conversation's start, 10 MiB of an idle heap.
func (s *Server) keptRequestBody(p []byte) (string, bool) {
	if len(p) <= callBodyLimit {
		return keptRequestBody(p)
	}
	if same, ok := s.recentHead(p[:callBodyLimit]); ok {
		return same, true
	}
	return captureRequestBody(p)
}

// recentHead is a cut request body in the ring equal to head, each kept
// string compared once: calls that share one hold the same bytes.
func (s *Server) recentHead(head []byte) (string, bool) {
	var kept [recentMost]string
	n := 0
	s.mu.Lock()
	for i := len(s.recent) - 1; i >= 0 && n < len(kept); i-- {
		b := s.recent[i].RequestBody
		if !s.recent[i].RequestTruncated || len(b) != len(head) {
			continue
		}
		dup := false
		for _, k := range kept[:n] {
			if unsafe.StringData(k) == unsafe.StringData(b) {
				dup = true
				break
			}
		}
		if !dup {
			kept[n] = b
			n++
		}
	}
	s.mu.Unlock()
	// another conversation's start differs near its cut first: its last
	// KiB is compared before the rest
	end := len(head) - 1<<10
	for _, b := range kept[:n] {
		if b[end:] == string(head[end:]) && b[:end] == string(head[:end]) {
			return b, true
		}
	}
	return "", false
}

type captureResponseWriter struct {
	http.ResponseWriter
	body capturedBody
	// full: the whole body, for the request archive, when it is on
	full *spool
	// whole: the whole body, for an observer that asks for it uncut (#538)
	whole *spool
	// tools: whether the reply calls a tool, for a turn's end (turns)
	tools *toolScan
	// live: the reply counted for the Routing page while it is out
	// (live.go), nil when it isn't
	live *liveRow
}

func (w *captureResponseWriter) Write(p []byte) (int, error) {
	w.live.observe(p)
	w.body.add(p)
	w.tools.add(p)
	if w.full != nil {
		w.full.add(p)
	}
	if w.whole != nil {
		w.whole.add(p)
	}
	return w.ResponseWriter.Write(p)
}

// spool keeps a body whole for the request archive, beyond the first 256
// KiB Recent calls holds: in a temporary file, not in memory, up to limit
// bytes; past that only its size is counted. A negative limit keeps every
// byte (#538). A file that can't be written leaves what was kept so far, cut.
type spool struct {
	pattern string // empty uses the request archive

	f           *os.File
	limit, kept int64
	size        int64 // every byte that came, kept or not
	failed      bool
}

func (s *spool) add(p []byte) {
	s.size += int64(len(p))
	if s.failed || (s.limit >= 0 && s.kept >= s.limit) || len(p) == 0 {
		return
	}
	if s.f == nil {
		pattern := s.pattern
		if pattern == "" {
			pattern = "magpie-archive-*"
		}
		f, err := os.CreateTemp("", pattern)
		if err != nil {
			s.failed = true
			return
		}
		s.f = f
	}
	n := int64(len(p))
	if s.limit >= 0 {
		n = min(n, s.limit-s.kept)
	}
	if _, err := s.f.Write(p[:n]); err != nil {
		s.failed = true
		return
	}
	s.kept += n
}

// cut is whether less than the whole body was kept.
func (s *spool) cut() bool { return s.kept < s.size }

// read is what was kept, the file gone after.
func (s *spool) read() ([]byte, error) {
	if s.f == nil {
		return nil, nil
	}
	defer s.discard()
	if _, err := s.f.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	// kept is what the file holds: read into one buffer of that size,
	// where ReadAll grew one by doubling, to about twice the reply
	b := make([]byte, s.kept)
	n, err := io.ReadFull(s.f, b)
	if err == io.ErrUnexpectedEOF || err == io.EOF {
		err = nil
	}
	return b[:n], err
}

// open is what was kept, to be read from its start, and its size; the
// caller discards the spool once it is read. A reader that needs only
// some of it reads it a piece at a time (prevReplyIn), never all at once.
func (s *spool) open() (io.Reader, int64, error) {
	if s.f == nil {
		return nil, 0, nil
	}
	if _, err := s.f.Seek(0, io.SeekStart); err != nil {
		return nil, 0, err
	}
	return s.f, s.kept, nil
}

// discard removes the file: nothing is kept.
func (s *spool) discard() {
	if s.f != nil {
		s.f.Close()
		os.Remove(s.f.Name())
		s.f = nil
	}
}

func (w *captureResponseWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// withBodies hands a call's captured request and reply to its usage
// record while an observer wants them (the OTLP export's bodies, #538) —
// their secrets scrubbed as the request archive's are, on top of the
// placeholders Mask secrets puts in — and leaves the record without them
// otherwise. A call captured whole (usage.WholeBodies) carries them in
// wholeIn/wholeOut; otherwise the first 256 KiB Recent calls keeps is what
// goes.
func withBodies(rec *usage.Record, c *Call) {
	if usage.ObservedBodies() == usage.NoBodies {
		return
	}
	in, inCut := c.RequestBody, c.RequestTruncated
	if c.wholeIn != nil {
		in, inCut = string(c.wholeIn), c.wholeInCut
	}
	if c.maskIn != nil {
		if m := c.maskIn.body(); c.wholeIn != nil {
			in = string(m)
		} else {
			in, inCut = captureRequestBody(m)
		}
	}
	out, outCut := c.ResponseBody, c.ResponseTruncated
	if c.wholeOut != nil {
		out, outCut = string(c.wholeOut), c.wholeOutCut
	}
	rec.BodyIn = bodyForExport(in, inCut)
	rec.BodyOut = bodyForExport(out, outCut)
}

func bodyForExport(body string, cut bool) string {
	if body == "" {
		return ""
	}
	// ScrubJSON only reads what it is given, and gives it back when it
	// takes nothing out: the body is read in place and kept as it is
	// then, not copied to bytes and back to a string (two copies of up
	// to 256 KiB for each body of each attempt an observer is told).
	in := unsafe.Slice(unsafe.StringData(body), len(body))
	if out := redact.ScrubJSON(in); len(out) != len(in) || unsafe.SliceData(out) != unsafe.SliceData(in) {
		body = string(out)
	}
	if cut {
		body += usage.BodyCut
	}
	return body
}
