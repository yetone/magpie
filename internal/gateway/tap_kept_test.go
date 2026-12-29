package gateway

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/artifact"
	"github.com/yetone/magpie/internal/provider"
)

// blocksFrom is a provider answering every Messages call with a stream of
// n blocks, each the event given with its number for #.
func blocksFrom(t *testing.T, n int, each string) (sent int) {
	t.Helper()
	pre, post, _ := strings.Cut("event: content_block_start\ndata: "+each+"\n\n", "#")
	many := make([]byte, 0, 32<<10)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "event: message_start\ndata: "+`{"type":"message_start","message":{"id":"m","type":"message","role":"assistant","content":[],"usage":{"input_tokens":1}}}`+"\n\n")
		b := many[:0]
		for i := range n {
			b = append(b, pre...)
			b = fmt.Append(b, i)
			b = append(b, post...)
			if len(b) > 31<<10 || i == n-1 {
				if _, err := w.Write(b); err != nil {
					return
				}
				b = b[:0]
			}
		}
		io.WriteString(w, sse("event: message_delta\ndata: "+`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":1}}`,
			"event: message_stop\ndata: "+`{"type":"message_stop"}`))
	}))
	t.Cleanup(srv.Close)
	if err := provider.Save(provider.Provider{ID: "fake", Name: "Fake", Key: "sk-fake", Anthropic: srv.URL, Models: []string{"claude-sonnet-4-5"}}); err != nil {
		t.Fatal(err)
	}
	return n * (len(pre) + len(post) + 5)
}

// TestRoundOfEndlessBlocksIsCut: the chat page, and a page asking a model
// (sample, call, session), read a reply inside magpie and keep something of
// each block until its end. A provider that begins them one after another is
// stopped, and whoever asked is told why.
func TestRoundOfEndlessBlocksIsCut(t *testing.T) {
	if inOwnProcess(t) {
		return
	}
	n := 400_000
	if raceOn {
		n = 70_000
	}
	const (
		text = `{"type":"content_block_start","index":#,"content_block":{"type":"text","text":""}}`
		told = "calls or other parts"
	)
	watched := mostHeld
	if raceOn {
		watched = func(f func()) uint64 { f(); return 0 }
	}
	for _, c := range []struct {
		name string
		each string
		most uint64 // MB
		ask  func(t *testing.T) func() string
	}{
		{"chat page", text, 60, func(t *testing.T) func() string {
			fresh(t)
			h := New().Handler()
			return func() string {
				w := &countedOut{head: http.Header{}, code: 200}
				r := httptest.NewRequest("POST", ChatPagePath+"/anthropic/v1/messages", strings.NewReader(
					`{"model":"fake/claude-sonnet-4-5","messages":[{"role":"user","content":"go"}]}`))
				r.Header.Set("Content-Type", "application/json")
				r.Header.Set("x-api-key", "magpie-deepseek-chat")
				h.ServeHTTP(w, r)
				return string(w.tail)
			}
		}},
		{"sample", text, 60, func(t *testing.T) func() string {
			h := artifacts(t)
			a := selfPage(t, `{"sample":{}}`, nil)
			return func() string {
				code, lines, out := pageSample(h, a.ID, map[string]any{"t": ptok(t, a.ID), "messages": pageAsks("go")})
				_, _, fail := sampleText(lines)
				return fmt.Sprint(code, out, fail)
			}
		}},
		{"call", text, 60, func(t *testing.T) func() string {
			h := freshCalls(t)
			_, call := callPage(t, h)
			id := startCall(t, call, nil)
			return func() string {
				code, out := call("turn", map[string]any{"callId": id, "text": "hello"})
				return fmt.Sprint(code, out)
			}
		}},
		{"session", text, 60, func(t *testing.T) func() string {
			h := artifacts(t)
			a := selfPage(t, `{"session":{}}`, nil)
			return func() string {
				body, _ := json.Marshal(map[string]any{"t": ptok(t, a.ID), "op": "send", "text": "go"})
				r := httptest.NewRequest(http.MethodPost, ArtifactPagePath+a.ID+"/_api/session", strings.NewReader(string(body)))
				r.RemoteAddr, r.Host = "127.0.0.1:50001", "127.0.0.1:3425"
				r.Header.Set("Origin", "null")
				w := httptest.NewRecorder()
				h.ServeHTTP(w, r)
				var last artifact.SessionMessage
				soon(t, "the turn to end", func() bool {
					msgs, _ := artifact.SessionMessages(a.ID, "")
					if len(msgs) > 0 {
						last = msgs[len(msgs)-1]
					}
					return last.Role == "assistant" && last.Status != "streaming"
				})
				return fmt.Sprintf("%d %s %s", w.Code, last.Status, last.Error)
			}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			ask := c.ask(t)
			sent := blocksFrom(t, n, c.each)
			var said string
			held := watched(func() { said = ask() })
			t.Logf("sent %.1f MB, held %d MB, said %.200s", float64(sent)/1e6, held>>20, said[max(0, len(said)-200):])
			if !raceOn && held>>20 > c.most {
				t.Errorf("held %d MB of a reply of %.1f MB", held>>20, float64(sent)/1e6)
			}
			if !strings.Contains(said, told) {
				t.Errorf("whoever asked isn't told: %.300s", said)
			}
		})
	}
}

// TestTapHoldsNoMoreThanAReplyHas: what the reader is given of a stream is
// bounded in its blocks, in the values they come with, which take many times
// their bytes once decoded, and in its words. What a reply has goes through.
func TestTapHoldsNoMoreThanAReplyHas(t *testing.T) {
	event := func(name, data string) string { return "event: " + name + "\ndata: " + data + "\n\n" }
	block := func(result string) string {
		return event("content_block_start", `{"type":"content_block_start","index":0,"content_block":{"type":"web_search_tool_result","content":[`+result+`]}}`)
	}
	delta := event("content_block_delta", `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"`+strings.Repeat("word ", 200_000)+`"}}`)
	results := strings.TrimSuffix(strings.Repeat(`{"type":"web_search_result","title":"Go","url":"https://go.dev/"},`, 1000), ",")
	for _, c := range []struct {
		name, event string
		times       int
		over        bool
	}{
		{"a long reply's blocks", block(""), 2000, false},
		{"pages of search results", block(results), 100, false},
		{"a reply of 20 MB", delta, 20, false},
		{"blocks without end", block(""), 100_000, true},
		{"search results without end", block(results), 2000, true},
		{"one block of values alone", block(strings.TrimSuffix(strings.Repeat("{},", 5_000_000), ",")), 1, true},
		{"one other event of values alone", event("ping", `{"type":"ping","x":[`+strings.TrimSuffix(strings.Repeat("{},", 5_000_000), ",")+`]}`), 1, true},
		{"words without end", delta, 400, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			var given int
			tap := &sseTap{h: http.Header{"Content-Type": {"text/event-stream"}}, on: func(string, []byte) bool { given++; return true }}
			var err error
			for range c.times {
				if _, err = tap.Write([]byte(c.event)); err != nil {
					break
				}
			}
			if (err != nil) != c.over {
				t.Errorf("after %d of %d events: %v", given, c.times, err)
			}
			if _, err := tap.Write([]byte(event("message_stop", `{"type":"message_stop"}`))); (err != nil) != c.over {
				t.Errorf("then its end: %v", err)
			}
		})
	}
}
