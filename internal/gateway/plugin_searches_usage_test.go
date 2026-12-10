package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
	"github.com/yetone/magpie/internal/usage"
)

func besideFakePlugin(t *testing.T, id string, chatOnly bool, up http.Handler) string {
	t.Helper()
	bun := testenv.Bun(t)
	fresh(t)
	t.Setenv("MAGPIE_BUN", bun)
	t.Setenv("FAKE_ID", id)
	if chatOnly {
		t.Setenv("FAKE_CHAT_ONLY", "1")
		t.Setenv("FAKE_CHAT_SEARCHES", "1")
	} else {
		t.Setenv("FAKE_SEARCHES", "1")
	}
	t.Cleanup(plugin.Settle)
	testenv.FakeVendor(t, up)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	abs, _ := filepath.Abs("../plugin/testdata/fake/index.js")
	if _, err := plugin.Add(ctx, abs); err != nil {
		t.Fatal(err)
	}
	if _, err := plugin.Providers(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := plugin.APIKey(ctx, id, 0, nil, "k1", plugin.NewAccount); err != nil {
		t.Fatal(err)
	}
	return provider.PluginID(id)
}

// A chat-only plugin (Cursor) tells magpie how many searches its vendor ran
// inside the reply via usage.magpie_searches. magpie logs that many Web search
// rows, reports usage.server_tool_use.web_search_requests on Anthropic, adds N
// completed web_search_call items on Responses (keeping the answer's phase
// final_answer and replayable as next-turn input), and keeps the plugin's
// magpie_searches on relayed Chat replies. When magpie_searches is absent or zero, all three
// formats match existing output and log zero search rows (#9584).
func TestChatPluginMagpieSearchesToldAndLogged(t *testing.T) {
	var searches atomic.Int32
	var pendingZero atomic.Bool
	pid := besideFakePlugin(t, "cursor", true, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var q struct {
			Stream bool `json:"stream"`
		}
		_ = json.Unmarshal(b, &q)
		n := int(searches.Load())
		zero := pendingZero.Load()
		extra := ""
		if n > 0 {
			extra = fmt.Sprintf(`,"magpie_searches":%d`, n)
		}
		usageJSON := `{"prompt_tokens":120,"completion_tokens":18,"total_tokens":138,"prompt_tokens_details":{"cached_tokens":80,"cache_write_tokens":0}` + extra + `}`
		if zero {
			usageJSON = `{"prompt_tokens":0,"completion_tokens":0,"total_tokens":0,"prompt_tokens_details":{"cached_tokens":0,"cache_write_tokens":0}` + extra + `}`
		}
		if q.Stream {
			w.Header().Set("Content-Type", "text/event-stream")
			if zero {
				io.WriteString(w, sse(
					`data: {"id":"c1","object":"chat.completion.chunk","model":"fake-1","choices":[{"index":0,"delta":{"role":"assistant","tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"echo","arguments":"{}"}}]}}]}`,
					`data: {"id":"c1","object":"chat.completion.chunk","model":"fake-1","choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}],"usage":`+usageJSON+`}`,
					`data: [DONE]`))
				return
			}
			io.WriteString(w, sse(
				`data: {"id":"c1","object":"chat.completion.chunk","model":"fake-1","choices":[{"index":0,"delta":{"role":"assistant","content":"Searched answer."}}]}`,
				`data: {"id":"c1","object":"chat.completion.chunk","model":"fake-1","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":`+usageJSON+`}`,
				`data: [DONE]`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"id":"c1","object":"chat.completion","model":"fake-1","choices":[{"index":0,"message":{"role":"assistant","content":"Searched answer."},"finish_reason":"stop"}],"usage":`+usageJSON+`}`)
	}))

	h := New().Handler()
	call := func(path, body string) string {
		t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body.String())
		}
		return rec.Body.String()
	}
	rowsNow := func() []usage.Record {
		t.Helper()
		rows, _ := searchRows(t)
		return rows
	}

	model := pid + "/fake-1"
	for _, n := range []int{2, 0} {
		searches.Store(int32(n))
		// 1. Anthropic inbound (whole and stream)
		for _, stream := range []bool{false, true} {
			before := len(rowsNow())
			raw := call("/v1/messages", fmt.Sprintf(`{"model":%q,"max_tokens":64,"stream":%t,"messages":[{"role":"user","content":"search"}],"tools":[{"type":"web_search_20250305","name":"web_search"}]}`, model, stream))
			if got := len(rowsNow()) - before; got != n {
				t.Fatalf("anthropic n=%d stream=%t: search rows=%d, want %d", n, stream, got, n)
			}
			_, u := extractFinalAnthropicUsage(t, stream, raw)
			stu, has := u["server_tool_use"]
			if n == 0 {
				if has {
					t.Fatalf("anthropic n=0 stream=%t: unexpected server_tool_use in %v", stream, u)
				}
			} else {
				m, _ := stu.(map[string]any)
				if !has || m["web_search_requests"] != float64(n) {
					t.Fatalf("anthropic n=%d stream=%t: usage=%v, want web_search_requests=%d", n, stream, u, n)
				}
			}
			if _, leak := u["magpie_searches"]; leak {
				t.Fatalf("anthropic leaked magpie_searches: %v", u)
			}
		}

		// 2. Responses inbound (whole and stream)
		for _, stream := range []bool{false, true} {
			before := len(rowsNow())
			raw := call("/v1/responses", fmt.Sprintf(`{"model":%q,"stream":%t,"input":"search","tools":[{"type":"web_search"}]}`, model, stream))
			if got := len(rowsNow()) - before; got != n {
				t.Fatalf("responses n=%d stream=%t: search rows=%d, want %d", n, stream, got, n)
			}
			resObj, events := parseResponsesFinalAndEvents(t, stream, raw)
			output, _ := resObj["output"].([]any)
			var wsItems []map[string]any
			var msgPhase string
			for _, it := range output {
				m, _ := it.(map[string]any)
				switch m["type"] {
				case "web_search_call":
					id, _ := m["id"].(string)
					if !strings.HasPrefix(id, "ws_") || m["status"] != "completed" {
						t.Fatalf("responses stream=%t: malformed web_search_call item %v", stream, m)
					}
					wsItems = append(wsItems, m)
				case "message":
					msgPhase, _ = m["phase"].(string)
				}
			}
			if len(wsItems) != n {
				t.Fatalf("responses n=%d stream=%t: got %d web_search_call items, want %d: %v", n, stream, len(wsItems), n, output)
			}
			if msgPhase != "final_answer" {
				t.Fatalf("responses n=%d stream=%t: message phase=%q, want final_answer (output=%v)", n, stream, msgPhase, output)
			}
			if stream {
				completedEvents, doneSearchEvents := 0, 0
				for seq, ev := range events {
					if ev["sequence_number"] != float64(seq) {
						t.Fatalf("responses stream sequence broken at %d: %v", seq, ev)
					}
					switch ev["type"] {
					case "response.web_search_call.completed":
						completedEvents++
					case "response.output_item.done":
						if it, _ := ev["item"].(map[string]any); it["type"] == "web_search_call" {
							doneSearchEvents++
						}
					}
				}
				if completedEvents != n || doneSearchEvents != n {
					t.Fatalf("responses n=%d stream: completed=%d done=%d, want %d", n, completedEvents, doneSearchEvents, n)
				}
			}
			if n > 0 {
				// Replaying output into next turn's Responses input must parse cleanly.
				in := append([]any{map[string]any{"role": "user", "content": "search"}}, output...)
				in = append(in, map[string]any{"role": "user", "content": "follow up"})
				reqBytes, _ := json.Marshal(map[string]any{"model": model, "input": in, "tools": []any{map[string]any{"type": "web_search"}}})
				parsed, err := parseResponses(reqBytes)
				if err != nil {
					t.Fatalf("replayed web_search_call output failed parseResponses: %v", err)
				}
				var said []string
				for _, m := range parsed.Messages {
					said = append(said, m.Role+":"+text(m.Parts))
				}
				if !reflect.DeepEqual(said, []string{"user:search", "assistant:Searched answer.", "user:follow up"}) {
					t.Fatalf("replayed turn messages = %q", said)
				}
			}
		}

		// 3. Chat inbound passthrough (whole and stream): logs N search rows
		for _, stream := range []bool{false, true} {
			before := len(rowsNow())
			_ = call("/v1/chat/completions", fmt.Sprintf(`{"model":%q,"stream":%t,"web_search_options":{},"messages":[{"role":"user","content":"search"}]}`, model, stream))
			if got := len(rowsNow()) - before; got != n {
				t.Fatalf("chat passthrough n=%d stream=%t: search rows=%d, want %d", n, stream, got, n)
			}
		}
	}

	// 4. Zero-token pending tool step (prompt_tokens=0, completion_tokens=0, magpie_searches=1)
	// still propagates KUsage through chatDecoder and through the gateway.
	var dec chatDecoder
	var decUsage Usage
	if err := dec.decode(`{"id":"c1","choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":0,"completion_tokens":0,"magpie_searches":2}}`, func(ev Event) {
		if ev.Kind == KUsage {
			decUsage.add(ev.Usage)
		}
	}); err != nil {
		t.Fatal(err)
	}
	if decUsage.searches != 2 {
		t.Fatalf("chatDecoder zero-token step searches = %d, want 2", decUsage.searches)
	}
	searches.Store(1)
	pendingZero.Store(true)
	rawAnth := call("/v1/messages", fmt.Sprintf(`{"model":%q,"max_tokens":64,"messages":[{"role":"user","content":"search"}],"tools":[{"type":"web_search_20250305","name":"web_search"},{"name":"echo","input_schema":{"type":"object"}}]}`, model))
	_, uAnth := extractFinalAnthropicUsage(t, false, rawAnth)
	if stu, _ := uAnth["server_tool_use"].(map[string]any); stu["web_search_requests"] != float64(1) {
		t.Fatalf("zero-token pending step lost magpie_searches on Anthropic: %v", uAnth)
	}
}

// An Anthropic plugin model reporting usage.magpie_searches is also read by
// aUsage and searchTally: translated Responses gets N completed web_search_call
// items, translated Chat tells it as magpie_searches, Usage.anthropic() turns it into
// server_tool_use.web_search_requests without leaking magpie_searches, and
// logNativeSearches logs N search rows (#9584).
func TestAnthropicPluginMagpieSearchesToldAndLogged(t *testing.T) {
	var au aUsage
	if err := json.Unmarshal([]byte(`{"input_tokens":15,"output_tokens":6,"magpie_searches":2}`), &au); err != nil {
		t.Fatal(err)
	}
	u := au.usage()
	if u.searches != 2 {
		t.Fatalf("aUsage.usage().searches = %d, want 2", u.searches)
	}
	b, err := json.Marshal(u.anthropic())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "magpie_searches") || !strings.Contains(string(b), `"web_search_requests":2`) {
		t.Fatalf("Usage.anthropic() = %s", b)
	}

	pid := besideFakePlugin(t, "anthplug", false, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var q struct {
			Stream bool `json:"stream"`
		}
		_ = json.Unmarshal(body, &q)
		if q.Stream {
			w.Header().Set("Content-Type", "text/event-stream")
			io.WriteString(w, sse(
				"event: message_start\n"+`data: {"type":"message_start","message":{"id":"m1","type":"message","role":"assistant","model":"fake-claude","content":[],"usage":{"input_tokens":20,"output_tokens":0}}}`,
				"event: content_block_start\n"+`data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
				"event: content_block_delta\n"+`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Found."}}`,
				"event: content_block_stop\n"+`data: {"type":"content_block_stop","index":0}`,
				"event: message_delta\n"+`data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":5,"magpie_searches":2}}`,
				"event: message_stop\n"+`data: {"type":"message_stop"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"id":"m1","type":"message","role":"assistant","model":"fake-claude","content":[{"type":"text","text":"Found."}],"stop_reason":"end_turn","usage":{"input_tokens":20,"output_tokens":5,"magpie_searches":2}}`)
	}))

	h := New().Handler()
	call := func(path, body string) string {
		t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body.String())
		}
		return rec.Body.String()
	}
	rowsNow := func() []usage.Record {
		t.Helper()
		rows, _ := searchRows(t)
		return rows
	}

	model := pid + "/fake-claude"
	// Translated to Chat (whole and stream): logs 2 search rows, tells
	// magpie_searches and none of Anthropic's search fields.
	for _, stream := range []bool{false, true} {
		before := len(rowsNow())
		raw := call("/v1/chat/completions", fmt.Sprintf(`{"model":%q,"stream":%t,"web_search_options":{},"messages":[{"role":"user","content":"search"}]}`, model, stream))
		if got := len(rowsNow()) - before; got != 2 {
			t.Fatalf("anthropic->chat stream=%t: search rows=%d, want 2", stream, got)
		}
		if !strings.Contains(raw, `"magpie_searches":2`) || strings.Contains(raw, "server_tool_use") || strings.Contains(raw, "web_search_requests") {
			t.Fatalf("translated chat reply's search fields: %s", raw)
		}
	}
	// Translated to Responses: 2 completed web_search_call items + 2 search rows.
	before := len(rowsNow())
	rawResp := call("/v1/responses", fmt.Sprintf(`{"model":%q,"input":"search","tools":[{"type":"web_search"}]}`, model))
	if got := len(rowsNow()) - before; got != 2 {
		t.Fatalf("anthropic->responses: search rows=%d, want 2", got)
	}
	resObj, _ := parseResponsesFinalAndEvents(t, false, rawResp)
	output, _ := resObj["output"].([]any)
	ws := 0
	for _, it := range output {
		if m, _ := it.(map[string]any); m["type"] == "web_search_call" && m["status"] == "completed" {
			ws++
		}
	}
	if ws != 2 {
		t.Fatalf("anthropic->responses: got %d web_search_call items, want 2: %v", ws, output)
	}
}

func parseResponsesFinalAndEvents(t *testing.T, stream bool, raw string) (map[string]any, []map[string]any) {
	t.Helper()
	if !stream {
		var body map[string]any
		if err := json.Unmarshal([]byte(raw), &body); err != nil {
			t.Fatalf("unmarshal responses json: %v\n%s", err, raw)
		}
		return body, nil
	}
	var events []map[string]any
	var final map[string]any
	for _, line := range strings.Split(raw, "\n") {
		data, ok := strings.CutPrefix(line, "data: ")
		if !ok || strings.TrimSpace(data) == "" {
			continue
		}
		var ev map[string]any
		if err := json.Unmarshal([]byte(data), &ev); err != nil {
			t.Fatalf("unmarshal responses sse %q: %v", data, err)
		}
		events = append(events, ev)
		if ev["type"] == "response.completed" {
			final, _ = ev["response"].(map[string]any)
		}
	}
	if final == nil {
		t.Fatalf("no response.completed in stream:\n%s", raw)
	}
	return final, events
}
