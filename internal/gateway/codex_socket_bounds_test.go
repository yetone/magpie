package gateway

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/tidwall/gjson"
)

// socketSaying is a ChatGPT backend whose socket answers its n-th turn (from
// 1) with say, and whose HTTP route counts what it is asked.
func socketSaying(t *testing.T, say func(ctx context.Context, c *websocket.Conn, turn int, msg []byte)) (posts, opened *atomic.Int64) {
	t.Helper()
	socketOn(t)
	posts, opened = new(atomic.Int64), new(atomic.Int64)
	var turns atomic.Int64
	chatgpt(t, func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/responses") {
			http.NotFound(w, r)
			return
		}
		if !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
			posts.Add(1)
			http.Error(w, "not over HTTP", http.StatusBadGateway)
			return
		}
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer c.CloseNow()
		opened.Add(1)
		c.SetReadLimit(-1)
		for {
			_, msg, err := c.Read(r.Context())
			if err != nil {
				return
			}
			say(r.Context(), c, int(turns.Add(1)), msg)
		}
	})
	return posts, opened
}

func sayFrames(ctx context.Context, c *websocket.Conn, frames ...string) {
	for _, f := range frames {
		if c.Write(ctx, websocket.MessageText, []byte(f)) != nil {
			return
		}
	}
}

func eventsUpTo(t *testing.T, most int) {
	t.Helper()
	was := eventMost
	eventMost = most
	t.Cleanup(func() { eventMost = was })
}

func saidCompleted(id string) string {
	return fmt.Sprintf(`{"type":"response.completed","response":{"id":%q,"usage":{"input_tokens":7,"output_tokens":1}}}`, id)
}

func turnReply(body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	codexServe(rec, body)
	return rec
}

// A stream over HTTP has events of at most eventMost; a socket's frame was
// read whole however long it was, a few hundred KB on the wire for as many
// MB held.
func TestCodexSocketFrameIsBounded(t *testing.T) {
	const long = 64 << 20
	for _, first := range []bool{true, false} {
		t.Run(fmt.Sprintf("first=%v", first), func(t *testing.T) {
			eventsUpTo(t, 1<<20)
			var given atomic.Int64
			posts, opened := socketSaying(t, func(ctx context.Context, c *websocket.Conn, _ int, _ []byte) {
				if !first {
					sayFrames(ctx, c, `{"type":"response.created","response":{"id":"r1"}}`)
				}
				w, err := c.Writer(ctx, websocket.MessageText)
				if err != nil {
					return
				}
				w.Write([]byte(`{"type":"response.output_text.delta","delta":"`))
				part := []byte(strings.Repeat("y", 64<<10))
				for given.Load() < long {
					if _, err := w.Write(part); err != nil {
						return
					}
					given.Add(int64(len(part)))
				}
				w.Write([]byte(`"}`))
				w.Close()
				sayFrames(ctx, c, saidCompleted("r1"))
			})
			rec := turnReply(keptTurn("long", "gpt-5.5", userPing))
			if n := given.Load(); n >= long {
				t.Errorf("a frame of %d MB was read whole, of at most 1", n>>20)
			}
			if body := rec.Body.String(); !strings.Contains(body, "longer than magpie holds") {
				t.Errorf("%d, the caller isn't told why: %.300s", rec.Code, body)
			}
			if posts.Load() != 0 || opened.Load() != 1 {
				t.Errorf("asked again: %d sockets, %d over HTTP", opened.Load(), posts.Load())
			}
		})
	}
}

// The frames ahead of a reply are held together until it begins.
func TestCodexSocketPreludeIsBounded(t *testing.T) {
	eventsUpTo(t, 1<<20)
	limits := `{"type":"codex.rate_limits","plan_type":"plus","pad":"` + strings.Repeat("y", 900<<10) + `"}`
	posts, opened := socketSaying(t, func(ctx context.Context, c *websocket.Conn, _ int, _ []byte) {
		sayFrames(ctx, c, limits, limits, limits, limits, limits, limits,
			`{"type":"response.created","response":{"id":"r1"}}`, saidCompleted("r1"))
	})
	rec := turnReply(keptTurn("prelude", "gpt-5.5", userPing))
	if body := rec.Body.String(); !strings.Contains(body, "longer than magpie holds") {
		t.Errorf("%d, with %d KB ahead of the reply: %.300s", rec.Code, len(body)>>10, body)
	}
	if posts.Load() != 0 || opened.Load() != 1 {
		t.Errorf("asked again: %d sockets, %d over HTTP", opened.Load(), posts.Load())
	}
}

// What is noted of a reply for the conversation's next turn grew with the
// reply. One too long to note still goes to the caller whole; its socket
// isn't kept, and the next turn goes whole.
func TestCodexSocketLongReplyIsNotNoted(t *testing.T) {
	item := func(i int) string {
		return fmt.Sprintf(`{"type":"response.output_item.done","output_index":%d,"item":{"type":"message","id":"m%d"}}`, i, i)
	}
	for _, c := range []struct {
		name  string
		items int
		wide  int // one item more, of as many members with a name of 100 KB
		kept  int
	}{
		{"a thousand items", 1000, 0, 1},
		{"many items", 40_000, 0, 0},
		{"long names", 1, 64, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			var next atomic.Pointer[string]
			posts, _ := socketSaying(t, func(ctx context.Context, conn *websocket.Conn, turn int, msg []byte) {
				if turn > 1 {
					prev := gjson.GetBytes(msg, "previous_response_id").String()
					next.Store(&prev)
					sayFrames(ctx, conn, fmt.Sprintf(`{"type":"response.created","response":{"id":"r2","previous_response_id":%q}}`, prev),
						saidCompleted("r2"))
					return
				}
				sayFrames(ctx, conn, `{"type":"response.created","response":{"id":"r1"}}`)
				for i := range c.items {
					sayFrames(ctx, conn, item(i))
				}
				if c.wide > 0 {
					var b strings.Builder
					b.WriteString(`{"type":"response.output_item.done","item":{"type":"message"`)
					for i := range c.wide {
						fmt.Fprintf(&b, `,"%s%d":1`, strings.Repeat("n", 100<<10), i)
					}
					sayFrames(ctx, conn, b.String()+`}}`)
				}
				sayFrames(ctx, conn, saidCompleted("r1"))
			})
			rec := turnReply(keptTurn("noted", "gpt-5.5", userPing))
			body := rec.Body.String()
			if n := strings.Count(body, "event: response.output_item.done\n"); rec.Code != 200 || n < c.items ||
				!strings.Contains(body, "event: response.completed\n") {
				t.Fatalf("%d, %d of %d items and no end", rec.Code, n, c.items)
			}
			if n := codexKeptCount(); n != c.kept {
				t.Errorf("%d sockets kept, not %d", n, c.kept)
			}
			// the client sends back the first thousand items at most: it
			// is only whether the next turn is answered that counts
			items := []string{userPing}
			for i := range min(c.items, 1000) {
				items = append(items, fmt.Sprintf(`{"type":"message","id":"m%d"}`, i))
			}
			rec = turnReply(keptTurn("noted", "gpt-5.5", append(items, userAgain)...))
			if rec.Code != 200 || !strings.Contains(rec.Body.String(), "event: response.completed\n") {
				t.Fatalf("the next turn: %d %.300s", rec.Code, rec.Body.String())
			}
			if prev := next.Load(); prev == nil || (*prev == "r1") != (c.kept == 1) {
				t.Errorf("the next turn carries on from %v", prev)
			}
			if posts.Load() != 0 {
				t.Errorf("%d over HTTP", posts.Load())
			}
		})
	}
}

// A socket kept for its conversation's next turn held that turn's
// instructions and tools whole, to compare them.
func TestCodexKeptTurnsHoldNoFields(t *testing.T) {
	const turns, each = 8, 8 << 20
	socketSaying(t, func(ctx context.Context, c *websocket.Conn, turn int, _ []byte) {
		id := fmt.Sprintf("r%d", turn)
		sayFrames(ctx, c, `{"type":"response.created","response":{"id":"`+id+`"}}`, saidCompleted(id))
	})
	held := func() int64 {
		runtime.GC()
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		return int64(m.HeapAlloc)
	}
	was := held()
	long := strings.Repeat("be brief ", each/9)
	s := New()
	for i := range turns {
		req := httptest.NewRequest("POST", CodexPath+"/responses", strings.NewReader(
			strings.Replace(keptTurn(fmt.Sprintf("conv-%d", i), "gpt-5.5", userPing), "be brief", long, 1)))
		req.Header.Set("Authorization", "Bearer chatgpt-token")
		req.Header.Set("chatgpt-account-id", "acct-1")
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatalf("%d %.300s", rec.Code, rec.Body.String())
		}
	}
	if n := codexKeptCount(); n != turns {
		t.Fatalf("%d sockets kept, of %d", n, turns)
	}
	// the last requests' prompts, kept for the request's page, aren't the
	// sockets'
	s.trace.mu.Lock()
	s.trace.bodies = nil
	s.trace.mu.Unlock()
	// long itself is one of them
	if got := held() - was; got > 4*each {
		t.Errorf("%d MB held for %d turns of %d MB", got>>20, turns, each>>20)
	}
	runtime.KeepAlive(long)
}

// The backend says next to nothing on a socket no turn is on.
func TestCodexIdleSocketFrameIsBounded(t *testing.T) {
	socketSaying(t, func(ctx context.Context, c *websocket.Conn, _ int, _ []byte) {
		sayFrames(ctx, c, `{"type":"response.created","response":{"id":"r1"}}`, saidCompleted("r1"))
		go func() {
			for codexKeptCount() == 0 && ctx.Err() == nil {
				time.Sleep(time.Millisecond)
			}
			sayFrames(ctx, c, `{"type":"codex.rate_limits","pad":"`+strings.Repeat("y", 4<<20)+`"}`)
		}()
	})
	if rec := turnReply(keptTurn("idle", "gpt-5.5", userPing)); rec.Code != 200 {
		t.Fatalf("%d %.300s", rec.Code, rec.Body.String())
	}
	soon(t, "the socket is let go of", func() bool { return codexKeptCount() == 0 })
}

// The headers a frame names are taken as an HTTP reply's are, which Go's
// client bounds.
func TestCodexSocketHeadersAreBounded(t *testing.T) {
	for _, c := range []struct {
		size int
		want bool
	}{{100, true}, {2 << 20, false}} {
		state := strings.Repeat("s", c.size)
		t.Run(fmt.Sprint(c.size), func(t *testing.T) {
			socketSaying(t, func(ctx context.Context, conn *websocket.Conn, _ int, _ []byte) {
				sayFrames(ctx, conn, `{"type":"codex.response.metadata","headers":{"x-codex-turn-state":"`+state+`"}}`,
					`{"type":"response.created","response":{"id":"r1"}}`, saidCompleted("r1"))
			})
			rec := turnReply(keptTurn("headers", "gpt-5.5", userPing))
			if got := rec.Header().Get("X-Codex-Turn-State") == state; rec.Code != 200 || got != c.want {
				t.Errorf("%d, handed on: %v", rec.Code, got)
			}
		})
	}
}
