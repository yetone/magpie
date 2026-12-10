package gateway

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/provider"
)

// chatUsages is every usage a Chat reply carried: the whole reply's, or
// each stream chunk's that has one.
func chatUsages(t *testing.T, stream bool, raw string) []map[string]any {
	t.Helper()
	if !stream {
		var body struct {
			Usage map[string]any `json:"usage"`
		}
		if err := json.Unmarshal([]byte(raw), &body); err != nil {
			t.Fatalf("unmarshal chat reply: %v\n%s", err, raw)
		}
		if body.Usage == nil {
			return nil
		}
		return []map[string]any{body.Usage}
	}
	var out []map[string]any
	for _, line := range strings.Split(raw, "\n") {
		data, ok := strings.CutPrefix(line, "data: ")
		if !ok || strings.TrimSpace(data) == "" || strings.TrimSpace(data) == "[DONE]" {
			continue
		}
		var ch struct {
			Usage map[string]any `json:"usage"`
		}
		if err := json.Unmarshal([]byte(data), &ch); err != nil {
			t.Fatalf("unmarshal chat chunk %q: %v", data, err)
		}
		if ch.Usage != nil {
			out = append(out, ch.Usage)
		}
	}
	return out
}

// toldSearchesIn is each magpie_searches a Chat reply told, in order.
func toldSearchesIn(usages []map[string]any) []any {
	var out []any
	for _, u := range usages {
		if v, ok := u["magpie_searches"]; ok {
			out = append(out, v)
		}
	}
	return out
}

func postChatSearch(t *testing.T, h http.Handler, body string) string {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("chat: %d %s", rec.Code, rec.Body.String())
	}
	return rec.Body.String()
}

// A Chat reply translated from another protocol tells the web searches
// that ran in it as usage.magpie_searches, beside magpie_deferred, once:
// on the whole reply's usage, or on the one stream chunk that carries
// usage (aabbccgg, #9584: a Claude subscription's or an Anthropic
// plugin's searches asked on Chat could not be billed). An upstream that
// says its count twice (message_start and message_delta, here 2 both
// times) is one count of 2, never 4, in the reply and in the request
// log's Web search rows. A reply with no search tells no field.
func TestTranslatedChatRepliesTellSearches(t *testing.T) {
	var searches atomic.Int32
	pid := besideFakePlugin(t, "anthsearch", false, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var q struct {
			Stream bool `json:"stream"`
		}
		_ = json.Unmarshal(body, &q)
		extra := ""
		if n := searches.Load(); n != 0 {
			extra = fmt.Sprintf(`,"magpie_searches":%d`, n)
		}
		if q.Stream {
			w.Header().Set("Content-Type", "text/event-stream")
			io.WriteString(w, sse(
				"event: message_start\n"+`data: {"type":"message_start","message":{"id":"m1","type":"message","role":"assistant","model":"fake-claude","content":[],"usage":{"input_tokens":20,"output_tokens":0`+extra+`}}}`,
				"event: content_block_start\n"+`data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
				"event: content_block_delta\n"+`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Found."}}`,
				"event: content_block_stop\n"+`data: {"type":"content_block_stop","index":0}`,
				"event: message_delta\n"+`data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":5`+extra+`}}`,
				"event: message_stop\n"+`data: {"type":"message_stop"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"id":"m1","type":"message","role":"assistant","model":"fake-claude","content":[{"type":"text","text":"Found."}],"stop_reason":"end_turn","usage":{"input_tokens":20,"output_tokens":5`+extra+`}}`)
	}))
	h := New().Handler()
	model := pid + "/fake-claude"
	for _, n := range []int{2, 0} {
		searches.Store(int32(n))
		for _, stream := range []bool{false, true} {
			before, _ := searchRows(t)
			raw := postChatSearch(t, h, fmt.Sprintf(`{"model":%q,"stream":%t,"stream_options":{"include_usage":true},"web_search_options":{},"messages":[{"role":"user","content":"search"}]}`, model, stream))
			after, _ := searchRows(t)
			if got := len(after) - len(before); got != n {
				t.Fatalf("n=%d stream=%t: %d Web search rows, want %d", n, stream, got, n)
			}
			usages := chatUsages(t, stream, raw)
			if len(usages) != 1 {
				t.Fatalf("n=%d stream=%t: %d usages told, want 1:\n%s", n, stream, len(usages), raw)
			}
			told := toldSearchesIn(usages)
			if n == 0 {
				if len(told) != 0 {
					t.Fatalf("stream=%t: a reply with no search told magpie_searches %v", stream, told)
				}
			} else if len(told) != 1 || told[0] != float64(n) {
				t.Fatalf("n=%d stream=%t: magpie_searches told %v, want one %d:\n%s", n, stream, told, n, raw)
			}
			u := usages[0]
			if u["prompt_tokens"] != float64(20) || u["completion_tokens"] != float64(5) {
				t.Fatalf("n=%d stream=%t: the context counts changed: %v", n, stream, u)
			}
			if strings.Contains(raw, "server_tool_use") || strings.Contains(raw, "web_search_requests") {
				t.Fatalf("n=%d stream=%t: Anthropic's search field leaked into Chat: %s", n, stream, raw)
			}
		}
	}
}

// A Chat reply relayed from a chat-only plugin (Cursor's) tells the
// plugin's own magpie_searches, which is the count magpie books from it:
// a positive count as it came, once, on the chunk that carries usage,
// and the same number of Web search rows (never twice). A count of none
// (0, a negative) is left out, as on a translated reply, so both Chat
// paths keep one contract (#9584).
func TestPassthroughChatRepliesTellSearches(t *testing.T) {
	var said atomic.Value
	said.Store("")
	pid := besideFakePlugin(t, "cursorish", true, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var q struct {
			Stream bool `json:"stream"`
		}
		_ = json.Unmarshal(body, &q)
		extra := ""
		if v := said.Load().(string); v != "" {
			extra = `,"magpie_searches":` + v
		}
		usageJSON := `{"prompt_tokens":120,"completion_tokens":18,"total_tokens":138` + extra + `}`
		if q.Stream {
			w.Header().Set("Content-Type", "text/event-stream")
			io.WriteString(w, sse(
				`data: {"id":"c1","object":"chat.completion.chunk","model":"fake-1","choices":[{"index":0,"delta":{"role":"assistant","content":"Searched answer."}}]}`,
				`data: {"id":"c1","object":"chat.completion.chunk","model":"fake-1","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`,
				`data: {"id":"c1","object":"chat.completion.chunk","model":"fake-1","choices":[],"usage":`+usageJSON+`}`,
				`data: [DONE]`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"id":"c1","object":"chat.completion","model":"fake-1","choices":[{"index":0,"message":{"role":"assistant","content":"Searched answer."},"finish_reason":"stop"}],"usage":`+usageJSON+`}`)
	}))
	h := New().Handler()
	model := pid + "/fake-1"
	for _, c := range []struct {
		said string
		want int
	}{{"2", 2}, {"", 0}, {"0", 0}, {"-1", 0}} {
		said.Store(c.said)
		for _, stream := range []bool{false, true} {
			before, _ := searchRows(t)
			raw := postChatSearch(t, h, fmt.Sprintf(`{"model":%q,"stream":%t,"stream_options":{"include_usage":true},"web_search_options":{},"messages":[{"role":"user","content":"search"}]}`, model, stream))
			after, _ := searchRows(t)
			if got := len(after) - len(before); got != c.want {
				t.Fatalf("said %q stream=%t: %d Web search rows, want %d", c.said, stream, got, c.want)
			}
			usages := chatUsages(t, stream, raw)
			if len(usages) != 1 {
				t.Fatalf("said %q stream=%t: %d usages told, want 1:\n%s", c.said, stream, len(usages), raw)
			}
			told := toldSearchesIn(usages)
			if c.want == 0 {
				if len(told) != 0 {
					t.Fatalf("said %q stream=%t: a count of none was told as %v:\n%s", c.said, stream, told, raw)
				}
			} else if len(told) != 1 || told[0] != float64(c.want) {
				t.Fatalf("said %q stream=%t: magpie_searches told %v, want one %d:\n%s", c.said, stream, told, c.want, raw)
			}
			if u := usages[0]; u["prompt_tokens"] != float64(120) || u["completion_tokens"] != float64(18) {
				t.Fatalf("said %q stream=%t: the context counts changed: %v", c.said, stream, u)
			}
		}
	}
}

// Usage.chat tells searches as magpie_searches beside magpie_deferred,
// leaves it out at zero, and never in the context counts; a relayed
// usage's count is told as searchTally reads it.
func TestChatUsageTellsSearches(t *testing.T) {
	u := Usage{Input: 10, Output: 3, searches: 3, Deferred: &Usage{Input: 7, Output: 1}}
	m := u.chat()
	if m["magpie_searches"] != 3 || m["prompt_tokens"] != 10 || m["magpie_deferred"] == nil {
		t.Fatalf("Usage.chat() = %v", m)
	}
	if _, ok := (Usage{Input: 10}).chat()["magpie_searches"]; ok {
		t.Fatal("Usage.chat() told magpie_searches with no search")
	}
	for raw, want := range map[string]string{
		`{"prompt_tokens":1,"magpie_searches":2}`:   `{"prompt_tokens":1,"magpie_searches":2}`,
		`{"prompt_tokens":1,"magpie_searches":0}`:   `{"prompt_tokens":1}`,
		`{"prompt_tokens":1,"magpie_searches":-3}`:  `{"prompt_tokens":1}`,
		`{"prompt_tokens":1,"magpie_searches":"2"}`: `{"prompt_tokens":1,"magpie_searches":2}`,
		`{"prompt_tokens":1}`:                       `{"prompt_tokens":1}`,
	} {
		out, _ := tidyUsage(json.RawMessage(raw))
		var got, w map[string]any
		json.Unmarshal(out, &got)
		json.Unmarshal([]byte(want), &w)
		if fmt.Sprint(got) != fmt.Sprint(w) {
			t.Errorf("tidyUsage(%s) = %s, want %s", raw, out, want)
		}
		var tally searchTally
		tally.see(provider.Chat, []byte(`{"usage":`+raw+`}`))
		if n := int(gjson.GetBytes(out, "magpie_searches").Int()); n != tally.count() {
			t.Errorf("tidyUsage(%s) told %d searches, magpie booked %d", raw, n, tally.count())
		}
	}
}
