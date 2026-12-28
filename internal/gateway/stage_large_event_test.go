package gateway

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// eventEndEach is eventEnd as it was, a byte at a time.
func eventEndEach(b []byte) int {
	for i := 0; i+1 < len(b); i++ {
		if b[i] != '\n' {
			continue
		}
		if b[i+1] == '\n' {
			return i + 2
		}
		if b[i+1] == '\r' && i+2 < len(b) && b[i+2] == '\n' {
			return i + 3
		}
	}
	return -1
}

// Every string of up to eight of the bytes an event's end is made of, cut
// anywhere: the end is where it was, and looking on after the first part
// finds what looking through it all does.
func TestEventEndFromWhereItWas(t *testing.T) {
	const of = "a\r\n"
	n := 1
	for size := 0; size <= 8; size++ {
		for k := range n {
			b := make([]byte, size)
			for i, v := 0, k; i < size; i, v = i+1, v/len(of) {
				b[i] = of[v%len(of)]
			}
			want := eventEndEach(b)
			if got := eventEnd(b); got != want {
				t.Fatalf("eventEnd(%q) = %d, want %d", b, got, want)
			}
			for cut := range size {
				if eventEndEach(b[:cut]) >= 0 {
					break
				}
				if got := eventEndFrom(b, eventUnended(b[:cut])); got != want {
					t.Fatalf("%q after %q: %d, want %d", b, b[:cut], got, want)
				}
			}
		}
		n *= len(of)
	}
}

// holdingStage is a reader of a relayed stream that holds the event or
// line it is in the middle of: write is given the next of the stream, and
// held is what the reader has kept, its own bytes.
type holdingStage struct {
	write func(b []byte)
	held  func() []byte
}

func holdingStages() map[string]func() holdingStage {
	type stage interface{ write(b []byte) []byte }
	plain := func(s stage, buf *[]byte) holdingStage {
		return holdingStage{func(b []byte) { s.write(b) }, func() []byte { return *buf }}
	}
	kept := func(s stage, buf *stageBuf) holdingStage {
		return holdingStage{func(b []byte) { s.write(b) }, func() []byte { return buf.b[buf.gone:] }}
	}
	names := map[string]bool{"get_weather": true}
	return map[string]func() holdingStage{
		"ids": func() holdingStage { s := &idTidy{}; return kept(s, &s.buf) },
		"phases": func() holdingStage {
			s := &phaseTidy{sse: true}
			return kept(s, &s.buf)
		},
		"enum": func() holdingStage { s := &responsesEnumTidy{}; return kept(s, &s.buf) },
		"tool ids": func() holdingStage {
			s := &toolUseIDs{sse: true}
			return kept(s, &s.buf)
		},
		"calls in text, Messages": func() holdingStage {
			s := &anthropicTextCalls{names: names, sse: true}
			return kept(s, &s.buf)
		},
		"calls in text, Responses": func() holdingStage {
			s := &responsesTextCalls{names: names, sse: true, seq: -1}
			return kept(s, &s.buf)
		},
		"calls in text, Gemini": func() holdingStage {
			s := &geminiTextCalls{names: names, sse: true}
			return plain(s, &s.buf)
		},
		"calls in text, Chat": func() holdingStage {
			s := &textCallTidy{names: names}
			return plain(s, &s.buf)
		},
		"reasoning": func() holdingStage {
			s := &reasoningTidy{sse: true}
			return kept(s, &s.buf)
		},
		"whole numbers": func() holdingStage {
			s := &intTidy{proto: provider.Responses, sse: true}
			return kept(s, &s.buf)
		},
		"thinking signatures": func() holdingStage {
			s := &sigFieldTidy{sse: true}
			return kept(s, &s.buf)
		},
		"carriage returns": func() holdingStage {
			s := &crTidy{proto: provider.Responses, sse: true}
			return plain(s, &s.buf)
		},
		"chat": func() holdingStage { s := &chatTidy{}; return plain(s, &s.buf) },
		"signatures": func() holdingStage {
			s := &sigTidy{sse: true, by: "p"}
			return plain(s, &s.buf)
		},
		"signatures noted": func() holdingStage {
			s := &sigTidy{sse: true, by: "p", native: true}
			return plain(s, &s.buf)
		},
		"namespaces":  func() holdingStage { s := &nsTidy{sse: true}; return plain(s, &s.buf) },
		"tool search": func() holdingStage { s := &searchTidy{}; return plain(s, &s.buf) },
		"prompt count": func() holdingStage {
			s := &startFill{estimate: func() int { return 1 }}
			return plain(s, &s.buf)
		},
		"free objects": func() holdingStage {
			s := &freeTidy{proto: provider.Responses, sse: true}
			return plain(s, &s.buf)
		},
		"the hold": func() holdingStage {
			s := newHoldWriter(httptest.NewRecorder(), true)
			s.header.Set("Content-Type", "text/event-stream")
			s.wantWhole = true
			return holdingStage{func(b []byte) { s.Write(b) }, func() []byte { return s.held.Bytes()[s.scanned:] }}
		},
		"the chat page": func() holdingStage {
			s := &sseTap{h: http.Header{"Content-Type": {"text/event-stream"}}, on: func(string, []byte) bool { return true }}
			return holdingStage{func(b []byte) { s.Write(b) }, func() []byte { return s.buf }}
		},
		"the loop guard": func() holdingStage {
			s := &loopGuard{}
			return holdingStage{func(b []byte) { s.feed(b) }, func() []byte { return s.pending }}
		},
		"the first token": func() holdingStage {
			s := &firstToken{start: time.Now()}
			return holdingStage{s.see, func() []byte { return s.pend }}
		},
		"the handover": func() holdingStage {
			s := newHoldWriter(httptest.NewRecorder(), true)
			s.over = &refusalHandover{proto: provider.Responses, seq: -1}
			return holdingStage{s.passOver, func() []byte { return s.over.pending }}
		},
		"a refusal after": func() holdingStage {
			s := newHoldWriter(httptest.NewRecorder(), true)
			return holdingStage{s.refusalAfter, func() []byte { return s.after }}
		},
		"a spliced reply": func() holdingStage {
			s := &splicedWriter{w: httptest.NewRecorder(), proto: provider.Responses}
			return holdingStage{func(b []byte) { s.Write(b) }, func() []byte { return s.pending }}
		},
		"interactions": func() holdingStage {
			s := &ixWriter{w: httptest.NewRecorder(), header: http.Header{}, sse: true, status: 200, open: -1}
			return holdingStage{func(b []byte) { s.Write(b) }, func() []byte { return s.buf }}
		},
		"Ollama": func() holdingStage {
			s := &ollamaWriter{w: httptest.NewRecorder(), header: http.Header{}, sse: true, status: 200}
			return holdingStage{func(b []byte) { s.Write(b) }, func() []byte { return s.buf }}
		},
		"reasoning recalled": func() holdingStage {
			from := &givenBody{}
			s := &recallTap{ReadCloser: from}
			return holdingStage{func(b []byte) { from.give(s, b) }, func() []byte { return s.line }}
		},
		"Copilot's opaque reasoning": func() holdingStage {
			from := &givenBody{}
			s := &copilotOpaqueTap{ReadCloser: from}
			return holdingStage{func(b []byte) { from.give(s, b) }, func() []byte { return s.buf }}
		},
	}
}

// givenBody is a reply's body whose next read is what give is given.
type givenBody struct{ next []byte }

func (g *givenBody) Read(p []byte) (int, error) {
	n := copy(p, g.next)
	g.next = g.next[n:]
	return n, nil
}

func (g *givenBody) Close() error { return nil }

// give has tap, which reads g, read b.
func (g *givenBody) give(tap io.Reader, b []byte) {
	g.next = b
	tap.Read(make([]byte, len(b)))
}

// What a reader holds of an event was looked through when it came: with an
// end written into those bytes since, the next write must not find it, as
// one that looks from the start again does. That was 9 GB of looking in
// each stage for an event of 24 MB, which comes in some 750 reads.
func TestHeldEventIsLookedThroughOnce(t *testing.T) {
	first := `data: {"type":"response.output_text.delta","item_id":"msg_1","output_index":0,"delta":"` + strings.Repeat("a", 100)
	second := strings.Repeat("b", 100)
	for name, make := range holdingStages() {
		t.Run(name, func(t *testing.T) {
			s := make()
			s.write([]byte(first))
			held := s.held()
			if string(held) != first {
				t.Fatalf("holds %q", held)
			}
			at := len(first) - 50
			copy(held[at:], "\n\n")
			s.write([]byte(second))
			want := first[:at] + "\n\n" + first[at+2:] + second
			if got := s.held(); string(got) != want {
				t.Fatalf("looked through what it held again: %d bytes left of %d", len(got), len(want))
			}
			// and the end that comes is found, and that of a small event
			// behind it in the same read
			copy(s.held()[at:], "aa")
			s.write([]byte("\"}\n"))
			s.write([]byte("\n" + `data: {"type":"response.in_progress"}` + "\n\n"))
			if got := s.held(); len(got) > 0 {
				t.Fatalf("still holds %d bytes, of events that ended", len(got))
			}
		})
	}
}

// A Responses reply with one event of 24 MB, as a picture's is, through
// two stages that hold it, in reads of 32 KB.
func BenchmarkStagesLargeEvent(b *testing.B) {
	ev := []byte(fmt.Sprintf("event: response.output_item.done\ndata: {\"type\":\"response.output_item.done\",\"output_index\":0,\"item\":{\"id\":\"ig_1\",\"type\":\"image_generation_call\",\"status\":\"completed\",\"result\":%q}}\n\n",
		strings.Repeat("iVBORw0KGgoAAAAN", 24<<20/16)))
	b.SetBytes(int64(len(ev)))
	b.ReportAllocs()
	for b.Loop() {
		made, ids := &reasoningTidy{sse: true}, &idTidy{}
		n := 0
		for p := range slices.Chunk(ev, 32<<10) {
			n += len(ids.write(made.write(p)))
		}
		n += len(ids.write(made.flush())) + len(ids.flush())
		made.buf.free()
		ids.buf.free()
		if n != len(ev) {
			b.Fatalf("%d bytes came out of %d", n, len(ev))
		}
	}
}
