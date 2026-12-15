package gateway

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/provider"
)

// roleStrictRelay is an Anthropic-compatible relay that takes only user and
// assistant messages, taking turns: a system message inside messages is
// refused by its index, as the relays 114514 on Discord used refused Claude
// Code's. It keeps each body it was sent.
type roleStrictRelay struct {
	mu     sync.Mutex
	bodies [][]byte
}

func (v *roleStrictRelay) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	v.mu.Lock()
	v.bodies = append(v.bodies, b)
	v.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	refuse := func(why string) {
		w.WriteHeader(400)
		msg, _ := json.Marshal(why)
		fmt.Fprintf(w, `{"type":"error","error":{"type":"invalid_request_error","message":%s}}`, msg)
	}
	last := ""
	for i, m := range gjson.GetBytes(b, "messages").Array() {
		role := m.Get("role").String()
		if role != "user" && role != "assistant" {
			refuse(fmt.Sprintf("messages.%d.role: Input should be 'user' or 'assistant'", i))
			return
		}
		if role == last {
			refuse(fmt.Sprintf("messages.%d: roles must alternate between user and assistant", i))
			return
		}
		last = role
	}
	io.WriteString(w, `{"id":"msg_1","type":"message","role":"assistant","model":"claude-opus-5-5","content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn","usage":{"input_tokens":1,"output_tokens":1}}`)
}

func (v *roleStrictRelay) all() [][]byte {
	v.mu.Lock()
	defer v.mu.Unlock()
	return append([][]byte(nil), v.bodies...)
}

// lastMark is where the last cache_control in a body's messages is: the
// message and its block, or -1, -1.
func lastMark(body []byte) (int, int) {
	mi, bi := -1, -1
	for i, m := range gjson.GetBytes(body, "messages").Array() {
		for j, b := range m.Get("content").Array() {
			if b.Get("cache_control").Exists() {
				mi, bi = i, j
			}
		}
	}
	return mi, bi
}

// 114514 on Discord (v0.1.6250, Claude Code 2.1.337 and 2.1.346 through two
// Anthropic-compatible relays): with the per-turn-control beta Claude Code
// ends each request with a {role: "system"} message holding the request's
// only cache_control in messages, and keeps it in the conversation after.
// The relays refuse a system message, and magpie moved every one's text,
// mark and all, onto the end of the top-level system: no breakpoint was
// left in the conversation and the system prompt changed every turn, so
// the cache read 15k to 21k of a 100k to 170k conversation. Since
// 62849fc828 one after the first reply is said as user text where it
// stood. On Claude Code's own turns of that shape, each turn's tools and
// system are the turn before's, marks aside, and from the second turn on
// each body is the turn before's up to that one's breakpoint, which is
// where Claude Code put it.
//
// Turns 1 and 2 are Claude Code's own, captured (its environment as the
// last message, then kept as a string without the mark); turns 3 and 4 go
// on in the reporter's shape, a reminder ending each.
func TestTurnSystemMessageKeepsTheCachedPrefix(t *testing.T) {
	fresh(t)
	up := &roleStrictRelay{}
	srv := httptest.NewServer(up)
	t.Cleanup(srv.Close)
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Key: "k", Anthropic: srv.URL,
		Models: []string{"claude-opus-5-5"}}); err != nil {
		t.Fatal(err)
	}
	h := New().Handler() // one gateway, which learns

	first := readClaudeCodeCapture(t, "1-turn.json")
	second := readClaudeCodeCapture(t, "2-turn.json")
	unmark := func(m any) {
		for _, b := range m.(map[string]any)["content"].([]any) {
			delete(b.(map[string]any), "cache_control")
		}
	}
	reminder := func(text string) map[string]any {
		return map[string]any{"role": "system", "content": []any{map[string]any{"type": "text",
			"text": "<system-reminder>\n" + text + "\n</system-reminder>", "cache_control": map[string]any{"type": "ephemeral"}}},
			"output_config": map[string]any{"effort": "medium"}}
	}
	next := func(msgs []any, said, asked, remind string) []any {
		// the turn before as Claude Code keeps it: its last message without
		// the mark, a system message's one text block as a string
		var out []any
		_ = json.Unmarshal(must(json.Marshal(msgs)), &out)
		lastMsg := out[len(out)-1].(map[string]any)
		if lastMsg["role"] == "system" {
			lastMsg["content"] = lastMsg["content"].([]any)[0].(map[string]any)["text"]
		} else {
			unmark(lastMsg)
		}
		return append(out,
			map[string]any{"role": "assistant", "content": []any{map[string]any{"type": "text", "text": said}}},
			map[string]any{"role": "user", "content": []any{map[string]any{"type": "text", "text": asked}}},
			reminder(remind))
	}
	third := capturedRequest{path: second.path, headers: second.headers, body: map[string]any{}}
	for k, v := range second.body {
		third.body[k] = v
	}
	third.body["messages"] = next(second.body["messages"].([]any), "Second answer.", "third turn", "The date is 2026-12-13.")
	fourth := capturedRequest{path: third.path, headers: third.headers, body: map[string]any{}}
	for k, v := range third.body {
		fourth.body[k] = v
	}
	fourth.body["messages"] = next(third.body["messages"].([]any), "Third answer.", "fourth turn", "The date is 2026-12-14.")

	var sent [][]byte
	for i, c := range []capturedRequest{first, second, third, fourth} {
		c.body["model"], c.body["stream"] = "relay/claude-opus-5-5", false
		b, _ := json.Marshal(c.body)
		req := httptest.NewRequest("POST", c.path, bytes.NewReader(b))
		for _, kv := range c.headers {
			req.Header.Add(kv[0], kv[1])
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatalf("turn %d: %d %s", i+1, rec.Code, rec.Body.String())
		}
		all := up.all()
		sent = append(sent, all[len(all)-1])
	}
	if n := len(up.all()); n != 5 {
		t.Errorf("relay asked %d times, want 5: the first turn again once after its 400, then each as it takes it", n)
	}

	for i, body := range sent {
		mi, bi := lastMark(body)
		if mi < 0 && i > 0 { // the first turn's, before any reply, goes on top
			t.Errorf("turn %d: no cache_control in messages: %.2000s", i+1, gjson.GetBytes(body, "messages").Raw)
		}
		// where Claude Code put it: on its system message's text, when the
		// turn ended on one after a reply (turns 3 and 4), said in place
		if i >= 2 {
			text := gjson.GetBytes(body, fmt.Sprintf("messages.%d.content.%d.text", mi, bi)).String()
			if !strings.HasPrefix(text, "<system-reminder>\n") || mi != len(gjson.GetBytes(body, "messages").Array())-1 {
				t.Errorf("turn %d: the mark is on messages.%d.content.%d %q, want the last message's reminder", i+1, mi, bi, text)
			}
		}
		if i == 0 {
			continue
		}
		// the turn before's body, up to and with its breakpoint, is this
		// one's: the tools, the system, every message before it, and that
		// message's blocks to the marked one, the marks aside (Claude Code
		// moves its own to the newest block)
		was := sent[i-1]
		pi, pb := lastMark(was)
		for _, f := range []string{"tools", "system"} {
			if a, b := gjson.GetBytes(was, f).Raw, gjson.GetBytes(body, f).Raw; a != b && (a == "" || b == "" || unmarked(t, a) != unmarked(t, b)) {
				t.Errorf("turn %d: %s differs from the turn before's", i+1, f)
			}
		}
		if pi < 0 {
			continue // the first turn's breakpoint was on the system
		}
		for k := 0; k < pi; k++ {
			a := gjson.GetBytes(was, fmt.Sprintf("messages.%d", k)).Raw
			b := gjson.GetBytes(body, fmt.Sprintf("messages.%d", k)).Raw
			if a != b {
				t.Errorf("turn %d: messages.%d = %.300s, the turn before sent %.300s", i+1, k, b, a)
			}
		}
		for k := 0; k <= pb; k++ {
			a := gjson.GetBytes(was, fmt.Sprintf("messages.%d.content.%d", pi, k)).Raw
			b := gjson.GetBytes(body, fmt.Sprintf("messages.%d.content.%d", pi, k)).Raw
			if b == "" || unmarked(t, a) != unmarked(t, b) {
				t.Errorf("turn %d: messages.%d.content.%d = %.300s, the turn before sent %.300s", i+1, pi, k, b, a)
			}
		}
		if a, b := gjson.GetBytes(was, fmt.Sprintf("messages.%d.role", pi)).String(), gjson.GetBytes(body, fmt.Sprintf("messages.%d.role", pi)).String(); a != b {
			t.Errorf("turn %d: messages.%d is %s, the turn before's %s", i+1, pi, b, a)
		}
	}
}
