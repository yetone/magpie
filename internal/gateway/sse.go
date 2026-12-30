package gateway

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/shelf"
)

// readSSE walks a server-sent event stream, calling fn with each event's
// name and data. Data lines of one event are joined with newlines.
func readSSE(r io.Reader, fn func(event, data string) error) error {
	return readSSEAlive(r, fn, nil)
}

// readSSEAlive is readSSE that also calls alive, when not nil, after each
// event and each comment: every sign that the stream is alive, a
// keepalive (": keepalive") as much as an answer. An error the upstream
// wrote as a JSON line of its own is read as the data event it means
// (bareErrors).
func readSSEAlive(r io.Reader, fn func(event, data string) error, alive func()) error {
	return readSSEViews(r, func(event string, data []byte) error { return fn(event, string(data)) }, alive)
}

// readSSEViews is readSSEAlive handing fn each event's data where it lies:
// the bytes are the reader's own, good only until fn returns, for a reader
// that keeps none of them past it (prevReplyIn), where the string made of
// every event was thousands of copies of a long reply dropped unread.
func readSSEViews(r io.Reader, fn func(event string, data []byte) error, alive func()) error {
	if _, ok := r.(*bareErrorReader); !ok {
		r = bareErrors(r)
	}
	// The scanner's buffer comes from a pool and goes back to it: no line
	// is kept past the scan that read it (readSSEAlive copies what fn is
	// given; readSSEViews' fn keeps none of it).
	held := readSSELines.Get()
	defer readSSELines.Put(held)
	sc := bufio.NewScanner(r)
	sc.Buffer((*held)[:0], 32<<20)
	var event string
	var named []string // the stream's event names, each made a string once
	var data []byte    // the event's data lines, joined with newlines
	lines := 0
	flush := func() error {
		if lines == 0 {
			event = ""
			return nil
		}
		err := fn(event, data)
		event, data, lines = "", data[:0], 0
		if err == nil && alive != nil {
			alive()
		}
		return err
	}
	for sc.Scan() {
		line := sc.Bytes()
		switch {
		case len(line) == 0:
			if err := flush(); err != nil {
				return err
			}
		case line[0] == ':':
			if alive != nil {
				alive()
			}
		case bytes.HasPrefix(line, readEventField):
			event = eventName(&named, bytes.TrimSpace(line[6:]))
		case bytes.HasPrefix(line, readDataField):
			if lines > 0 {
				data = append(data, '\n')
			}
			data = append(data, bytes.TrimPrefix(line[5:], readFieldSpace)...)
			lines++
		}
	}
	if err := flush(); err != nil {
		return err
	}
	return sc.Err()
}

// eventName is v as a string, the one named has if it has it: a stream
// names its events from a few names, again and again.
func eventName(named *[]string, v []byte) string {
	for _, n := range *named {
		if n == string(v) {
			return n
		}
	}
	n := string(v)
	if len(*named) < 16 {
		*named = append(*named, n)
	}
	return n
}

var (
	readEventField, readDataField, readFieldSpace = []byte("event:"), []byte("data:"), []byte(" ")
	// readSSELines are readSSEAlive's scanner buffers. Each stream read had
	// one of 64 KB made afresh: a live magpie's 35 minutes allocated
	// 46 MB of them.
	readSSELines = shelf.Of[[]byte]{New: func() *[]byte { b := make([]byte, 64<<10); return &b }}
)

// sseWriter writes events to a client and flushes each one, or, together,
// those an upstream sent at once.
type sseWriter struct {
	w     http.ResponseWriter
	f     http.Flusher
	begun bool
	wrote time.Time // when the client was last written to
	// together: an event isn't flushed as it is written, but by settle,
	// which who set it calls before it waits for anything (settled).
	// owed is that one is waiting for it.
	together, owed bool
	// answered: the error status the client was answered with in place
	// of the stream, nothing of it begun (a Gemini stream's, geminiEncoder),
	// and answeredSaid the error object it said, which the try is booked
	// by as a frame's would be (its code and reason with its message)
	answered     int
	answeredSaid string
	// member is the memberWriter beneath w, nil when there is none; an
	// encoder names its model as it would (modelName)
	member *memberWriter
	// out is the event event writes, made again in place for the next:
	// raw hands it on and nothing beneath keeps it (deltaOf's e.out is
	// the same). enc marshals into it, without json.Marshal's copy of
	// every event, and of a done event's whole text.
	out sseOut
	enc *json.Encoder
}

// sseOut is an sseWriter's event, which its encoder appends to.
type sseOut struct{ b []byte }

func (o *sseOut) Write(p []byte) (int, error) {
	o.b = append(o.b, p...)
	return len(p), nil
}

// modelName is the model a stream's event names: the name the
// memberWriter beneath would put in its place, so it finds nothing to
// change. Renaming an event is a copy of it, and Chat and Gemini name
// their model in every event of a reply.
func (s *sseWriter) modelName(model string) string {
	if s.member != nil {
		// the event goes next: the stream's start tells the writer it
		// is one, which the first event's name waits for
		s.begin()
		if t := s.member.streamName(); t != "" {
			return t
		}
	}
	return model
}

// memberWriterOf is the memberWriter a request's reply is written through, nil
// when there is none.
func memberWriterOf(r *http.Request) *memberWriter {
	m, _ := r.Context().Value(memberKey{}).(*memberWriter)
	return m
}

func newSSEWriter(w http.ResponseWriter) *sseWriter {
	f, _ := w.(http.Flusher)
	return &sseWriter{w: w, f: f}
}

func (s *sseWriter) begin() {
	if s.begun {
		return
	}
	s.begun = true
	h := s.w.Header()
	h.Set("Content-Type", "text/event-stream; charset=utf-8")
	h.Set("Cache-Control", "no-cache")
	if h.Get("Connection") == "" { // a handed-off gateway's close stays (closesWhenHandedOff)
		h.Set("Connection", "keep-alive")
	}
	h.Set("X-Accel-Buffering", "no")
	s.w.WriteHeader(http.StatusOK)
	s.flush()
	s.wrote = time.Now()
}

func (s *sseWriter) flush() {
	s.owed = false
	if s.f != nil {
		s.f.Flush()
	}
}

// settle sends on the events together held back.
func (s *sseWriter) settle() {
	if s.owed {
		s.flush()
	}
}

// settled has the events a reply is translated into go to the client each
// time the upstream's stream rd is about to be waited on, in place of one
// by one: the three events a vendor sent at once were three writes, each
// waking the client, and one event at a time is still sent at once, since
// the next read follows it. lock is held around every write to s, by the
// keepalive's goroutine too, which settles what it wrote itself. apart ends
// it: from there on each event goes as it is written again.
func (s *sseWriter) settled(rd io.Reader, lock sync.Locker) (apart func()) {
	b, ok := rd.(*bareErrorReader)
	if !ok {
		return func() {}
	}
	s.together = true
	b.waits = func() {
		lock.Lock()
		defer lock.Unlock()
		s.settle()
	}
	return func() {
		b.waits = nil
		lock.Lock()
		defer lock.Unlock()
		s.together = false
		s.settle()
	}
}

// quiet is how long the client has had nothing from s; a stream not yet
// begun has been quiet for ever.
func (s *sseWriter) quiet() time.Duration {
	if !s.begun {
		return 1<<63 - 1
	}
	return time.Since(s.wrote)
}

// comment writes an SSE comment, which every event stream reader skips:
// no event, only the news that the stream is alive. No blank line after
// it: openai-go v2 (Crush) reads a blank line as an event even with no
// data, and fails on it ("unexpected end of JSON input").
func (s *sseWriter) comment(text string) {
	s.begin()
	io.WriteString(s.w, ": "+text+"\n")
	s.flush()
	s.wrote = time.Now()
}

// event writes one event; a JSON-marshallable value or a raw string.
func (s *sseWriter) event(name string, v any) {
	switch v.(type) {
	case string, []byte, json.RawMessage:
		s.raw(sseBytes(name, v))
		return
	}
	b := s.out.b[:0]
	if name != "" {
		b = append(b, "event: "...)
		b = append(b, name...)
		b = append(b, '\n')
	}
	s.out.b = append(b, "data: "...)
	if s.enc == nil {
		s.enc = json.NewEncoder(&s.out)
	}
	// as json.Marshal writes it, HTML escaped, with the newline Encode
	// ends it in as the first of the two. A value Marshal fails on was
	// written as nothing, and Encode writes nothing of one.
	if s.enc.Encode(v) != nil {
		s.out.b = append(s.out.b, '\n')
	}
	s.out.b = append(s.out.b, '\n')
	s.raw(s.out.b)
}

// raw writes one event as sseBytes makes it: its lines and the blank
// line after.
func (s *sseWriter) raw(b []byte) {
	s.begin()
	s.w.Write(b)
	if s.together {
		s.owed = true
	} else {
		s.flush()
	}
	s.wrote = time.Now()
}

// sseBytes is one event's bytes as the stream carries them: v is a
// JSON-marshallable value or a raw string.
func sseBytes(name string, v any) []byte {
	var b bytes.Buffer
	if name != "" {
		b.WriteString("event: ")
		b.WriteString(name)
		b.WriteByte('\n')
	}
	b.WriteString("data: ")
	switch x := v.(type) {
	case string:
		b.WriteString(x)
	case []byte:
		b.Write(x)
	case json.RawMessage:
		b.Write(x)
	default:
		j, _ := json.Marshal(x)
		b.Write(j)
	}
	b.WriteString("\n\n")
	return b.Bytes()
}
