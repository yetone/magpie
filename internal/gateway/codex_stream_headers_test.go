package gateway

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/yetone/magpie/internal/provider"
)

// TestCodexSocketStreamsWithoutHoldWriter: a single-account Codex turn over
// the gateway's Responses WebSocket when codexUpstreamOn skips holdWriter
// (RetryCount=0 with no fallback, or the final retry after an overload with
// nothing sent yet). Both codexSocket (CodexTurnURL) and the ChatGPT backend
// omit Content-Type on a 200 stream; without text/event-stream set before
// WriteHeader, socketTurnWriter buffered the whole SSE stream and answered
// 502 "the reply was neither a stream nor a response" (WaiooT on X).
func TestCodexSocketStreamsWithoutHoldWriter(t *testing.T) {
	hdr := http.Header{
		"Authorization":      {"Bearer chatgpt-token"},
		"Chatgpt-Account-Id": {"acct-1"},
		"Openai-Beta":        {"responses_websockets=2026-02-06"},
		"User-Agent":         {"codex_cli_rs/0.166.0"},
	}
	turn := `{"type":"response.create","model":"gpt-5.5","stream":true,"store":false,"input":[` + userHi + `]}`
	item := `{"type":"message","role":"assistant","content":[{"type":"output_text","text":"pong"}]}`

	t.Run("upstream websocket with RetryCount 0", func(t *testing.T) {
		codexSignedIn(t)
		socketOn(t)
		retryRulesSet(t, 0, "", "")
		var sockets atomic.Int64
		up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
				http.Error(w, "expected websocket", http.StatusUpgradeRequired)
				return
			}
			c, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			defer c.CloseNow()
			sockets.Add(1)
			if _, _, err := c.Read(r.Context()); err != nil {
				return
			}
			for _, fr := range []string{
				`{"type":"response.created","response":{"id":"r_ws0"}}`,
				`{"type":"response.output_text.delta","delta":"pong"}`,
				`{"type":"response.output_item.done","output_index":0,"item":` + item + `}`,
				`{"type":"response.completed","response":{"id":"r_ws0","status":"completed","output":[` + item + `],"usage":{"input_tokens":7,"output_tokens":1}}}`,
			} {
				if c.Write(r.Context(), websocket.MessageText, []byte(fr)) != nil {
					return
				}
			}
			c.Close(websocket.StatusNormalClosure, "")
		}))
		t.Cleanup(up.Close)
		was := provider.CodexBase
		provider.CodexBase = up.URL + "/backend-api/codex"
		t.Cleanup(func() { provider.CodexBase = was })

		_, ts := sockServer(t)
		c, _, err := dialSock(t, ts, CodexPath+"/responses", hdr)
		if err != nil {
			t.Fatal(err)
		}
		got := c.turn(turn)
		if last(got).Get("type").String() != "response.completed" {
			t.Fatalf("got terminal frame %s (all: %v), want response.completed", last(got).Raw, got)
		}
		if sockets.Load() != 1 {
			t.Fatalf("upstream websocket count = %d, want 1", sockets.Load())
		}
	})

	t.Run("final retry after 503 with empty Content-Type", func(t *testing.T) {
		codexSignedIn(t)
		fastPauses(t)
		retryRulesSet(t, 1, "", "")
		var posts atomic.Int64
		up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			io.ReadAll(r.Body)
			if posts.Add(1) == 1 {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusServiceUnavailable)
				io.WriteString(w, overloadedStatus)
				return
			}
			w.Header()["Content-Type"] = nil
			w.WriteHeader(http.StatusOK)
			io.WriteString(w, sse(
				`event: response.created`+"\n"+`data: {"type":"response.created","response":{"id":"r_r1"}}`,
				`event: response.output_text.delta`+"\n"+`data: {"type":"response.output_text.delta","delta":"pong"}`,
				`event: response.output_item.done`+"\n"+`data: {"type":"response.output_item.done","output_index":0,"item":`+item+`}`,
				`event: response.completed`+"\n"+`data: {"type":"response.completed","response":{"id":"r_r1","status":"completed","output":[`+item+`],"usage":{"input_tokens":7,"output_tokens":1}}}`,
			))
		}))
		t.Cleanup(up.Close)
		was := provider.CodexBase
		provider.CodexBase = up.URL + "/backend-api/codex"
		t.Cleanup(func() { provider.CodexBase = was })

		_, ts := sockServer(t)
		c, _, err := dialSock(t, ts, CodexPath+"/responses", hdr)
		if err != nil {
			t.Fatal(err)
		}
		got := c.turn(turn)
		if last(got).Get("type").String() != "response.completed" {
			t.Fatalf("got terminal frame %s (all: %v), want response.completed", last(got).Raw, got)
		}
		if posts.Load() != 2 {
			t.Fatalf("upstream post count = %d, want 2", posts.Load())
		}
	})

	t.Run("streams delta before upstream finishes", func(t *testing.T) {
		codexSignedIn(t)
		socketOn(t)
		retryRulesSet(t, 0, "", "")
		release := make(chan struct{})
		var once sync.Once
		unlock := func() { once.Do(func() { close(release) }) }

		up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			c, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			defer c.CloseNow()
			if _, _, err := c.Read(r.Context()); err != nil {
				return
			}
			for _, fr := range []string{
				`{"type":"response.created","response":{"id":"r_live"}}`,
				`{"type":"response.output_text.delta","delta":"first"}`,
			} {
				if c.Write(r.Context(), websocket.MessageText, []byte(fr)) != nil {
					return
				}
			}
			select {
			case <-release:
			case <-r.Context().Done():
				return
			}
			_ = c.Write(r.Context(), websocket.MessageText, []byte(`{"type":"response.completed","response":{"id":"r_live","status":"completed","output":[],"usage":{"input_tokens":7,"output_tokens":1}}}`))
			c.Close(websocket.StatusNormalClosure, "")
		}))
		t.Cleanup(up.Close)
		// unlock before up.Close (LIFO) so a failed test doesn't stall shutdown
		t.Cleanup(unlock)
		was := provider.CodexBase
		provider.CodexBase = up.URL + "/backend-api/codex"
		t.Cleanup(func() { provider.CodexBase = was })

		_, ts := sockServer(t)
		c, _, err := dialSock(t, ts, CodexPath+"/responses", hdr)
		if err != nil {
			t.Fatal(err)
		}
		c.send(turn)
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		sawDelta := false
		for !sawDelta {
			_, b, err := c.c.Read(ctx)
			if err != nil {
				t.Fatalf("did not receive first delta before upstream completed: %v", err)
			}
			if strings.Contains(string(b), `"response.output_text.delta"`) {
				sawDelta = true
			}
		}
		unlock()
		got, err := c.until("response.completed", "error")
		if err != nil || last(got).Get("type").String() != "response.completed" {
			t.Fatalf("after release: err=%v got=%v", err, got)
		}
	})
}

// TestCodexUpstreamStreamHeaders: HTTP SSE replies from codexUpstreamOn carry
// text/event-stream (even when holdWriter is skipped and ChatGPT omits it) plus
// Cache-Control: no-cache and X-Accel-Buffering: no when unset, without
// overwriting an upstream Cache-Control or tagging non-stream / error replies.
func TestCodexUpstreamStreamHeaders(t *testing.T) {
	codexSignedIn(t)
	retryRulesSet(t, 0, "", "")
	var mode atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.ReadAll(r.Body)
		switch mode.Load() {
		case 0:
			w.Header()["Content-Type"] = nil
			w.WriteHeader(http.StatusOK)
			io.WriteString(w, codexAnswer)
		case 1:
			w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
			w.Header().Set("Cache-Control", "private, no-store")
			w.WriteHeader(http.StatusOK)
			io.WriteString(w, codexAnswer)
		case 2:
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			io.WriteString(w, `{"error":{"message":"bad request"}}`)
		}
	}))
	t.Cleanup(up.Close)
	was := provider.CodexBase
	provider.CodexBase = up.URL + "/backend-api/codex"
	t.Cleanup(func() { provider.CodexBase = was })

	s := New()
	post := func() *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, CodexPath+"/responses", strings.NewReader(oneAccountTurn))
		req.Header.Set("Authorization", "Bearer chatgpt-token")
		req.Header.Set("Chatgpt-Account-Id", "acct-1")
		req.Header.Set("Accept", "text/event-stream")
		s.Handler().ServeHTTP(rec, req)
		return rec
	}

	mode.Store(0)
	rec := post()
	if rec.Code != 200 {
		t.Fatalf("case 0: status %d: %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Content-Type"); got != "text/event-stream" {
		t.Errorf("case 0: Content-Type = %q, want text/event-stream", got)
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-cache" {
		t.Errorf("case 0: Cache-Control = %q, want no-cache", got)
	}
	if got := rec.Header().Get("X-Accel-Buffering"); got != "no" {
		t.Errorf("case 0: X-Accel-Buffering = %q, want no", got)
	}

	mode.Store(1)
	rec = post()
	if got := rec.Header().Get("Cache-Control"); got != "private, no-store" {
		t.Errorf("case 1: Cache-Control = %q, want upstream private, no-store", got)
	}
	if got := rec.Header().Get("X-Accel-Buffering"); got != "no" {
		t.Errorf("case 1: X-Accel-Buffering = %q, want no", got)
	}

	mode.Store(2)
	rec = post()
	if rec.Code != 400 {
		t.Fatalf("case 2: status %d", rec.Code)
	}
	if got := rec.Header().Get("X-Accel-Buffering"); got != "" {
		t.Errorf("case 2: X-Accel-Buffering = %q on 400, want empty", got)
	}

	// non-stream 200 on POST /responses with stream=false keeps no SSE headers
	mode.Store(0)
	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, CodexPath+"/responses", strings.NewReader(`{"model":"gpt-5.5","stream":false,"input":"ping"}`))
	req.Header.Set("Authorization", "Bearer chatgpt-token")
	req.Header.Set("Chatgpt-Account-Id", "acct-1")
	s.Handler().ServeHTTP(rec, req)
	if got := rec.Header().Get("X-Accel-Buffering"); got != "" {
		t.Errorf("stream=false: X-Accel-Buffering = %q, want empty", got)
	}
	if got := rec.Header().Get("Content-Type"); strings.Contains(got, "event-stream") {
		t.Errorf("stream=false: Content-Type = %q, must not be event-stream", got)
	}
}
