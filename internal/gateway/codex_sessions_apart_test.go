package gateway

import (
	"bufio"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/coder/websocket"
	"github.com/tidwall/gjson"
)

// Lixv28332301 on X: three Codex CLI sessions run at once through magpie,
// and one session's answer showed up in another. These tests run Codex's
// shape of that: several sessions on one account, one model and the same
// instructions and working folder, each its own session id, all at once,
// against a backend that answers from the conversation it holds for each
// socket as the real one does (previous_response_id names a reply of that
// socket's). Each session must be answered from its own conversation
// alone, whole, on every turn.

const (
	apartSessions = 8
	apartTurns    = 4
	apartEnv      = `{"type":"message","role":"user","content":[{"type":"input_text","text":"<environment_context><cwd>/repo</cwd></environment_context>"}]}`
)

// apartUser is session s's words on turn k, and apartReply the backend's
// answer to them with n items of conversation before it.
func apartUser(s, k int) string { return fmt.Sprintf("s%d says %d", s, k) }

func apartReply(user string, n int) string { return fmt.Sprintf("re %s after %d", user, n) }

func apartItem(role, text string) string {
	kind := "input_text"
	if role == "assistant" {
		kind = "output_text"
	}
	return fmt.Sprintf(`{"type":"message","role":%q,"content":[{"type":%q,"text":%q}]}`, role, kind, text)
}

// apartBackend is the ChatGPT backend's socket, holding each reply's
// conversation for the socket's next turn, as the real one keeps a
// response for previous_response_id on the socket it was made on.
func apartBackend(t *testing.T, f *fakeSocketBackend) {
	var mu sync.Mutex
	held := map[int]map[string][]gjson.Result{} // socket → reply id → its conversation
	n := 0
	f.frames = func(turn socketTurn) []string {
		msg := gjson.ParseBytes(turn.msg)
		sid := msg.Get("prompt_cache_key").String()
		mu.Lock()
		n++
		id := fmt.Sprintf("resp-%d", n)
		var conv []gjson.Result
		prev := msg.Get("previous_response_id").String()
		if prev != "" {
			was, ok := held[turn.socket][prev]
			if !ok {
				mu.Unlock()
				t.Errorf("%s: previous_response_id %s isn't a reply of socket %d", sid, prev, turn.socket)
				return []string{`{"type":"error","status":400,"error":{"type":"invalid_request_error","code":"previous_response_not_found","message":"Previous response not found."}}`}
			}
			conv = append(conv, was...)
		}
		mu.Unlock()
		conv = append(conv, msg.Get("input").Array()...)
		user := ""
		for _, it := range conv {
			text := it.Get("content.0.text").String()
			if it.Get("role").String() != "user" || strings.HasPrefix(text, "<") {
				continue
			}
			if !strings.HasPrefix(text, sid+" says ") {
				t.Errorf("session %s's turn on socket %d holds another session's words %q", sid, turn.socket, text)
			}
			user = text
		}
		// the session the socket was opened for, as its handshake says it
		got := turn.header.Get("Session-Id")
		if got == "" {
			got = turn.header.Get("Session_id")
		}
		if got != sid {
			t.Errorf("session %s's turn went on session %s's socket %d", sid, got, turn.socket)
		}
		text := apartReply(user, len(conv))
		item := apartItem("assistant", text)
		mu.Lock()
		if held[turn.socket] == nil {
			held[turn.socket] = map[string][]gjson.Result{}
		}
		held[turn.socket][id] = append(conv, gjson.Parse(item))
		mu.Unlock()
		created := fmt.Sprintf(`{"type":"response.created","response":{"id":%q}}`, id)
		if prev != "" {
			created = fmt.Sprintf(`{"type":"response.created","response":{"id":%q,"previous_response_id":%q}}`, id, prev)
		}
		done := strings.Replace(item, `"type":"message",`, `"id":"msg_`+id+`","type":"message","status":"completed",`, 1)
		return []string{
			created,
			fmt.Sprintf(`{"type":"response.output_item.added","output_index":0,"item":{"id":"msg_%s","type":"message","status":"in_progress","role":"assistant","content":[]}}`, id),
			fmt.Sprintf(`{"type":"response.output_text.delta","delta":%q}`, text),
			fmt.Sprintf(`{"type":"response.output_item.done","output_index":0,"item":%s}`, done),
			fmt.Sprintf(`{"type":"response.completed","response":{"id":%q,"usage":{"input_tokens":7,"output_tokens":1}}}`, id),
		}
	}
}

// apartText is the answer's words in an SSE reply or a socket's frames.
func apartText(events []gjson.Result) (string, bool) {
	var b strings.Builder
	done := false
	for _, e := range events {
		switch e.Get("type").String() {
		case "response.output_text.delta":
			b.WriteString(e.Get("delta").String())
		case "response.completed":
			done = true
		}
	}
	return b.String(), done
}

func apartSSE(body string) []gjson.Result {
	var out []gjson.Result
	sc := bufio.NewScanner(strings.NewReader(body))
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		if data, ok := strings.CutPrefix(sc.Text(), "data: "); ok {
			out = append(out, gjson.Parse(data))
		}
	}
	return out
}

func apartCheck(t *testing.T, f *fakeSocketBackend, deltas bool) {
	t.Helper()
	_, turns := f.counts()
	if turns != apartSessions*apartTurns {
		t.Fatalf("%d turns went on sockets, want %d", turns, apartSessions*apartTurns)
	}
	sent := 0
	for i := range turns {
		if gjson.GetBytes(f.turn(i).msg, "previous_response_id").Exists() {
			sent++
		}
	}
	// every turn after a session's first carries on from its last on the
	// socket the session kept: the path where a reply could be another's
	if want := apartSessions * (apartTurns - 1); deltas && (sent != want || f.opened() != apartSessions) {
		t.Errorf("%d of the turns went as a delta on %d sockets, want %d on %d", sent, f.opened(), want, apartSessions)
	}
}

// Codex over HTTP: each turn posts the whole conversation, and magpie
// sends the session's next turn on the socket it kept for it.
func TestCodexSessionsAtOnceGetTheirOwnReplies(t *testing.T) {
	socketOn(t)
	f := &fakeSocketBackend{keep: true}
	apartBackend(t, f)
	chatgpt(t, f.ServeHTTP)
	h := New().Handler()

	start := make(chan struct{})
	var wg sync.WaitGroup
	for s := range apartSessions {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			sid := fmt.Sprintf("s%d", s)
			items := []string{apartEnv}
			for k := 1; k <= apartTurns; k++ {
				user := apartUser(s, k)
				items = append(items, apartItem("user", user))
				body := `{"model":"gpt-5.5","stream":true,"store":false,"prompt_cache_key":"` + sid +
					`","instructions":"be brief","input":[` + strings.Join(items, ",") + `]}`
				rec := httptest.NewRecorder()
				req := httptest.NewRequest("POST", CodexPath+"/responses", strings.NewReader(body))
				req.Header.Set("Authorization", "Bearer chatgpt-token-acct-1")
				req.Header.Set("Chatgpt-Account-Id", "acct-1")
				req.Header.Set("Session_id", sid)
				req.Header.Set("User-Agent", "codex_cli_rs/0.169.0")
				h.ServeHTTP(rec, req)
				got, done := apartText(apartSSE(rec.Body.String()))
				if want := apartReply(user, 2*k); rec.Code != 200 || !done || got != want {
					t.Errorf("session %s turn %d: %d %q, want %q", sid, k, rec.Code, got, want)
					return
				}
				items = append(items, apartItem("assistant", got))
			}
		}()
	}
	close(start)
	wg.Wait()
	apartCheck(t, f, true)
}

// Codex over magpie's WebSocket: each session's socket sends only its new
// input after previous_response_id, magpie puts the conversation back
// together from what that socket was answered, and the turn goes on to
// the session's kept socket upstream.
func TestCodexSocketSessionsAtOnceGetTheirOwnReplies(t *testing.T) {
	socketOn(t)
	f := &fakeSocketBackend{keep: true}
	apartBackend(t, f)
	chatgpt(t, f.ServeHTTP)
	_, ts := sockServer(t)

	clients := make([]*sockClient, apartSessions)
	for s := range apartSessions {
		h := http.Header{"Authorization": {"Bearer chatgpt-token-acct-1"}, "Chatgpt-Account-Id": {"acct-1"},
			"Session_id": {fmt.Sprintf("s%d", s)}, "Openai-Beta": {"responses_websockets=2026-02-06"},
			"User-Agent": {"codex_cli_rs/0.169.0"}}
		c, _, err := dialSock(t, ts, CodexPath+"/responses", h)
		if err != nil {
			t.Fatal(err)
		}
		clients[s] = c
	}
	start := make(chan struct{})
	var wg sync.WaitGroup
	for s, c := range clients {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			sid := fmt.Sprintf("s%d", s)
			prev := ""
			for k := 1; k <= apartTurns; k++ {
				user := apartUser(s, k)
				input := apartItem("user", user)
				if k == 1 {
					input = apartEnv + "," + input
				}
				frame := `{"type":"response.create","model":"gpt-5.5","stream":true,"store":false,"prompt_cache_key":"` + sid +
					`","instructions":"be brief","input":[` + input + `]`
				if prev != "" {
					frame += `,"previous_response_id":"` + prev + `"`
				}
				if err := c.c.Write(t.Context(), websocket.MessageText, []byte(frame+"}")); err != nil {
					t.Errorf("session %s: %v", sid, err)
					return
				}
				got, err := c.until("response.completed", "response.failed", "response.incomplete", "error")
				text, done := apartText(got)
				if want := apartReply(user, 2*k); err != nil || !done || text != want {
					t.Errorf("session %s turn %d: %v %q, want %q (%v)", sid, k, err, text, want, got)
					return
				}
				prev = last(got).Get("response.id").String()
			}
		}()
	}
	close(start)
	wg.Wait()
	apartCheck(t, f, true)
}
