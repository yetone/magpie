package gateway

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const listedReadWrite = `{"jsonrpc":"2.0","id":1,"result":{"tools":[{"name":"read"},{"name":"write"}]}}`

// A key held to some of a server's tools isn't told of the others by an
// answer that ends early, ends its lines in \r, begins with a BOM, names
// another type or puts its batch in a batch; the tools it may use still
// reach it where the answer can be read.
func TestKeyMCPFilterHoldsEveryAnswer(t *testing.T) {
	fresh(t)
	var ct, body string
	was := RunMCP
	RunMCP = func(w http.ResponseWriter, r *http.Request, name string) {
		if ct != "" {
			w.Header().Set("Content-Type", ct)
		}
		io.WriteString(w, body)
	}
	t.Cleanup(func() { RunMCP = was })
	h := lanGuard(New().Handler())
	some := keyHeldToMCP(t, "Some", "fs/read")
	const events, one = "text/event-stream", "application/json"
	for _, c := range []struct {
		what, ct, body string
		read           bool // the tool the key may use is in the answer
	}{
		{"a stream", events, "id: 7\ndata: " + listedReadWrite + "\n\n", true},
		{"a stream with no empty line at its end", events, "id: 7\ndata: " + listedReadWrite + "\n", true},
		{"a stream with no line end at its end", events, "data: " + listedReadWrite, true},
		{"a stream cut in a message", events, "data: " + listedReadWrite[:len(listedReadWrite)-4], false},
		{"a stream whose lines end in CR", events, "id: 7\rdata: " + listedReadWrite + "\r\r", true},
		{"a stream whose lines end in CRLF", events, "id: 7\r\ndata: " + listedReadWrite + "\r\n\r\n", true},
		{"a stream after a BOM", events, "\ufeffdata: " + listedReadWrite + "\n\n", true},
		{"an answer", one, listedReadWrite, true},
		{"an answer after a BOM", one, "\ufeff" + listedReadWrite, true},
		{"an answer cut short", one, listedReadWrite[:len(listedReadWrite)-4], false},
		{"an answer as text", "text/plain; charset=utf-8", listedReadWrite, true},
		{"an answer of no type", "", listedReadWrite, true},
		{"a batch", one, "[" + listedReadWrite + "]", true},
		{"a batch in a batch", one, "[[" + listedReadWrite + "]]", false},
	} {
		t.Run(c.what, func(t *testing.T) {
			ct, body = c.ct, c.body
			r := httptest.NewRequest("POST", "/mcp/run/fs", strings.NewReader(toolsList))
			r.RemoteAddr, r.Host = here, "127.0.0.1:3425"
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("Authorization", "Bearer "+some)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if got := w.Body.String(); strings.Contains(got, "write") {
				t.Errorf("a key held to read is told of write: %d %q", w.Code, got)
			} else if strings.Contains(got, `"read"`) != c.read {
				t.Errorf("read listed: want %v, got %d %q", c.read, w.Code, got)
			}
		})
	}
}

// filterOf is a filter that leaves the tool write out, and where it writes.
func filterOf(ct string, held bool) (*mcpToolsFilter, *httptest.ResponseRecorder) {
	rec := httptest.NewRecorder()
	rec.Header().Set("Content-Type", ct)
	return &mcpToolsFilter{w: rec, held: held, edit: func(b []byte) ([]byte, bool) {
		return keepTools(b, func(tool string) bool { return tool != "write" })
	}}, rec
}

// An event stream comes out the same however it is cut on its way: its
// events in their order, the ones with nothing to leave out byte for byte.
func TestMCPFilterReadsAStreamInAnyPieces(t *testing.T) {
	const cut = `data: {"id":1,"jsonrpc":"2.0","result":{"tools":[{"name":"read"}]}}` + "\n"
	in := ": hello\n\n" +
		"event: endpoint\ndata: /messages?s=1\n\n" +
		"id: 1\r\ndata: " + listedReadWrite + "\r\n\r\n" +
		"\n\r\r\n" +
		"data: {\"jsonrpc\":\"2.0\",\rdata: \"method\":\"ping\"}\r\r" +
		"id: 2\rdata: " + listedReadWrite + "\r\r" +
		"id: 3\ndata: " + listedReadWrite + "\n\n" +
		": bye\n"
	want := ": hello\n\n" +
		"event: endpoint\ndata: /messages?s=1\n\n" +
		"id: 1\n" + cut + "\r\n" +
		"\n\r\r\n" +
		"data: {\"jsonrpc\":\"2.0\",\rdata: \"method\":\"ping\"}\r\r" +
		"id: 2\n" + cut + "\r" +
		"id: 3\n" + cut + "\n" +
		": bye\n"
	for _, held := range []bool{true, false} {
		for n := 1; n <= len(in); n++ {
			f, rec := filterOf("text/event-stream", held)
			for b := in; b != ""; {
				k := min(n, len(b))
				if _, err := io.WriteString(f, b[:k]); err != nil {
					t.Fatal(err)
				}
				b = b[k:]
			}
			f.finish()
			if got := rec.Body.String(); got != want {
				t.Fatalf("held %v, in pieces of %d:\n got %q\nwant %q", held, n, got, want)
			}
		}
	}
}

// A message longer than the gateway holds is no reason to hold on to all of
// it: a key held to some tools isn't given it, another caller is as it came.
func TestMCPFilterHoldsNoEndlessMessage(t *testing.T) {
	was := eventMost
	eventMost = 1 << 10
	t.Cleanup(func() { eventMost = was })
	for _, ct := range []string{"application/json", "text/event-stream"} {
		for _, held := range []bool{true, false} {
			f, rec := filterOf(ct, held)
			var sent bytes.Buffer
			var err error
			most := 0
			for range 100 {
				piece := strings.Repeat("x", 100)
				sent.WriteString(piece)
				if _, err = io.WriteString(f, piece); err != nil {
					break
				}
				most = max(most, f.buf.Len())
			}
			f.finish()
			if most > eventMost {
				t.Errorf("%s, held %v: %d bytes held", ct, held, most)
			}
			switch got := rec.Body.String(); {
			case held && (err == nil || strings.Contains(got, "xxx")):
				t.Errorf("%s: a held key got %d bytes of it, error %v", ct, len(got), err)
			case held && ct == "application/json" && rec.Code != http.StatusBadGateway:
				t.Errorf("a held key is answered %d", rec.Code)
			case !held && (err != nil || got != sent.String()):
				t.Errorf("%s: %d of %d bytes went on, error %v", ct, len(got), sent.Len(), err)
			}
		}
	}
}

// A long event is looked through once, however small its pieces, and a
// batch in a batch isn't read again at every level.
func TestMCPFilterReadsAnAnswerOnce(t *testing.T) {
	n, deep := 24<<20, 1_000
	if raceOn {
		n, deep = 4<<20, 200
	}
	inOneGo(t, "one long event in small pieces", func() {
		f, _ := filterOf("text/event-stream", true)
		f.w = unkept{f.w.Header()}
		io.WriteString(f, "data: ")
		piece := bytes.Repeat([]byte("x"), 1<<10)
		for range n >> 10 {
			f.Write(piece)
		}
		io.WriteString(f, "\n\n")
		f.finish()
	})
	batch := []byte(strings.Repeat("[", deep) + `"` + strings.Repeat("x", 4<<20) + `"` + strings.Repeat("]", deep))
	inOneGo(t, "a batch of batches", func() {
		f, _ := filterOf("application/json", true)
		f.w = unkept{f.w.Header()}
		f.Write(batch)
		f.finish()
	})
}

// unkept is a caller that reads its answer and keeps none of it.
type unkept struct{ h http.Header }

func (n unkept) Header() http.Header       { return n.h }
func (unkept) WriteHeader(int)             {}
func (unkept) Write(b []byte) (int, error) { return len(b), nil }
