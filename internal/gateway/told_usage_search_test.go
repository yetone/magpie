package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// extractFinalAnthropicUsage reads the final Anthropic usage object from
// either a whole JSON reply or an SSE stream's message_delta event, along
// with message_start's usage when streamed.
func extractFinalAnthropicUsage(t *testing.T, stream bool, raw string) (startUsageMap, finalUsageMap map[string]any) {
	t.Helper()
	if !stream {
		var msg struct {
			Usage map[string]any `json:"usage"`
		}
		if err := json.Unmarshal([]byte(raw), &msg); err != nil {
			t.Fatalf("unmarshal whole message: %v\nraw: %s", err, raw)
		}
		return nil, msg.Usage
	}
	for _, line := range strings.Split(raw, "\n") {
		data, ok := strings.CutPrefix(strings.TrimRight(line, "\r"), "data: ")
		if !ok {
			continue
		}
		var ev struct {
			Type    string `json:"type"`
			Message struct {
				Usage map[string]any `json:"usage"`
			} `json:"message"`
			Usage map[string]any `json:"usage"`
		}
		if json.Unmarshal([]byte(data), &ev) != nil {
			continue
		}
		switch ev.Type {
		case "message_start":
			startUsageMap = ev.Message.Usage
		case "message_delta":
			finalUsageMap = ev.Usage
		}
	}
	if finalUsageMap == nil {
		t.Fatalf("missing message_delta usage in stream:\n%s", raw)
	}
	return startUsageMap, finalUsageMap
}

// A Claude subscription search turn tells its own WebSearch count in the
// Anthropic reply's usage as server_tool_use.web_search_requests, both
// streamed and whole (#5448, #9584). magpie's web_fetch cards are not
// searches and add nothing to the count; a turn without searches omits
// server_tool_use altogether.
func TestClaudeSubscriptionSearchUsageTold(t *testing.T) {
	publicSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, "<html><head><title>Release</title></head><body><p>v1.27 out now.</p></body></html>")
	}))
	t.Cleanup(publicSrv.Close)

	script := `#!/bin/sh
if [ "$1" = auth ]; then echo '{"loggedIn":true,"authMethod":"claude.ai","apiProvider":"firstParty","email":"sf@example.com","subscriptionType":"max"}'; exit 0; fi
cb=$(cat "$(printf '%s\n' "$@" | grep -o '"claude-mcp-helper","[^"]*"' | head -1 | sed 's/.*","//; s/"$//')" 2>/dev/null || true)
while read -r line; do
  mode=$(cat "$TEST_SEARCH_MODE_FILE")
  target=$(cat "$TEST_FETCH_URL_FILE")
  case "$mode" in
    search_and_fetch)
      echo '{"type":"stream_event","event":{"type":"message_start","message":{"id":"m_s1","model":"claude-sonnet-5","usage":{"input_tokens":10,"cache_read_input_tokens":100}}}}'
      echo '{"type":"stream_event","event":{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"toolu_ws1","name":"WebSearch"}}}'
      echo '{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{\"query\":\"go 1.27\"}"}}}'
      echo '{"type":"stream_event","event":{"type":"content_block_stop","index":0}}'
      echo '{"type":"stream_event","event":{"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":12}}}'
      echo '{"type":"stream_event","event":{"type":"message_stop"}}'
      echo '{"type":"user","tool_use_result":{"query":"go 1.27","results":[{"content":[{"title":"Go 1.27","url":"https://go.dev/dl/"}]}]}}'
      echo '{"type":"stream_event","event":{"type":"message_start","message":{"id":"m_s2","model":"claude-sonnet-5","usage":{"input_tokens":14,"cache_read_input_tokens":150}}}}'
      if [ -n "$cb" ]; then
        echo '{"type":"stream_event","event":{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"toolu_wf1","name":"mcp__magpie__web_fetch"}}}'
        echo '{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{\"url\":\"'"$target"'\"}"}}}'
        echo '{"type":"stream_event","event":{"type":"content_block_stop","index":0}}'
        curl --noproxy '*' -s -X POST -H 'Content-Type: application/json' --data '{"tool_call_id":"toolu_wf1","name":"web_fetch","arguments":{"url":"'"$target"'"}}' "$cb" >/dev/null
      fi
      echo '{"type":"stream_event","event":{"type":"content_block_start","index":1,"content_block":{"type":"text","text":""}}}'
      echo '{"type":"stream_event","event":{"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"Go 1.27 is out."}}}'
      echo '{"type":"stream_event","event":{"type":"content_block_stop","index":1}}'
      echo '{"type":"stream_event","event":{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":20}}}'
      echo '{"type":"stream_event","event":{"type":"message_stop"}}'
      echo '{"type":"result","subtype":"success","is_error":false,"result":""}'
      ;;
    fetch_only)
      echo '{"type":"stream_event","event":{"type":"message_start","message":{"id":"m_f1","model":"claude-sonnet-5","usage":{"input_tokens":8}}}}'
      if [ -n "$cb" ]; then
        echo '{"type":"stream_event","event":{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"toolu_wf2","name":"mcp__magpie__web_fetch"}}}'
        echo '{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{\"url\":\"'"$target"'\"}"}}}'
        echo '{"type":"stream_event","event":{"type":"content_block_stop","index":0}}'
        curl --noproxy '*' -s -X POST -H 'Content-Type: application/json' --data '{"tool_call_id":"toolu_wf2","name":"web_fetch","arguments":{"url":"'"$target"'"}}' "$cb" >/dev/null
      fi
      echo '{"type":"stream_event","event":{"type":"content_block_start","index":1,"content_block":{"type":"text","text":""}}}'
      echo '{"type":"stream_event","event":{"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"Read page only."}}}'
      echo '{"type":"stream_event","event":{"type":"content_block_stop","index":1}}'
      echo '{"type":"stream_event","event":{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":9}}}'
      echo '{"type":"stream_event","event":{"type":"message_stop"}}'
      echo '{"type":"result","subtype":"success","is_error":false,"result":""}'
      ;;
    plain)
      echo '{"type":"stream_event","event":{"type":"message_start","message":{"id":"m_p1","model":"claude-sonnet-5","usage":{"input_tokens":6}}}}'
      echo '{"type":"stream_event","event":{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}}'
      echo '{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"No search needed."}}}'
      echo '{"type":"stream_event","event":{"type":"content_block_stop","index":0}}'
      echo '{"type":"stream_event","event":{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":5}}}'
      echo '{"type":"stream_event","event":{"type":"message_stop"}}'
      echo '{"type":"result","subtype":"success","is_error":false,"result":""}'
      ;;
    multi_in_one)
      echo '{"type":"stream_event","event":{"type":"message_start","message":{"id":"m_m1","model":"claude-sonnet-5","usage":{"input_tokens":10}}}}'
      echo '{"type":"stream_event","event":{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"toolu_ws_m1","name":"WebSearch"}}}'
      echo '{"type":"stream_event","event":{"type":"content_block_stop","index":0}}'
      echo '{"type":"stream_event","event":{"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":8}}}'
      echo '{"type":"stream_event","event":{"type":"message_stop"}}'
      echo '{"type":"user","tool_use_result":{"query":"go 1.27 and 1.26","results":[{"tool_use_id":"srvtoolu_1","content":[{"title":"Go 1.27","url":"https://go.dev/doc/go1.27"}]},"Comparing both releases.",{"tool_use_id":"srvtoolu_2","content":[{"title":"Go 1.26","url":"https://go.dev/doc/go1.26"}]}],"durationSeconds":1.8,"searchCount":2}}'
      echo '{"type":"stream_event","event":{"type":"message_start","message":{"id":"m_m2","model":"claude-sonnet-5","usage":{"input_tokens":14}}}}'
      echo '{"type":"stream_event","event":{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}}'
      echo '{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Both releases checked."}}}'
      echo '{"type":"stream_event","event":{"type":"content_block_stop","index":0}}'
      echo '{"type":"stream_event","event":{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":10}}}'
      echo '{"type":"stream_event","event":{"type":"message_stop"}}'
      echo '{"type":"result","subtype":"success","is_error":false,"result":""}'
      ;;
    error_only)
      echo '{"type":"stream_event","event":{"type":"message_start","message":{"id":"m_e1","model":"claude-sonnet-5","usage":{"input_tokens":10}}}}'
      echo '{"type":"stream_event","event":{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"toolu_ws_e1","name":"WebSearch"}}}'
      echo '{"type":"stream_event","event":{"type":"content_block_stop","index":0}}'
      echo '{"type":"stream_event","event":{"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":8}}}'
      echo '{"type":"stream_event","event":{"type":"message_stop"}}'
      echo '{"type":"user","tool_use_result":{"query":"denied query","results":["Web search error: max_uses_exceeded"],"durationSeconds":0.4,"searchCount":1}}'
      echo '{"type":"stream_event","event":{"type":"message_start","message":{"id":"m_e2","model":"claude-sonnet-5","usage":{"input_tokens":12}}}}'
      echo '{"type":"stream_event","event":{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}}'
      echo '{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Search budget spent."}}}'
      echo '{"type":"stream_event","event":{"type":"content_block_stop","index":0}}'
      echo '{"type":"stream_event","event":{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":7}}}'
      echo '{"type":"stream_event","event":{"type":"message_stop"}}'
      echo '{"type":"result","subtype":"success","is_error":false,"result":""}'
      ;;
    two_calls_across_own_tool)
      echo '{"type":"stream_event","event":{"type":"message_start","message":{"id":"m_t1","model":"claude-sonnet-5","usage":{"input_tokens":10}}}}'
      echo '{"type":"stream_event","event":{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"toolu_ws_t1","name":"WebSearch"}}}'
      echo '{"type":"stream_event","event":{"type":"content_block_stop","index":0}}'
      echo '{"type":"stream_event","event":{"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":6}}}'
      echo '{"type":"stream_event","event":{"type":"message_stop"}}'
      echo '{"type":"user","tool_use_result":{"query":"first search","results":[{"tool_use_id":"srvtoolu_a","content":[{"title":"First","url":"https://example.com/1"}]}]}}'
      echo '{"type":"stream_event","event":{"type":"message_start","message":{"id":"m_t2","model":"claude-sonnet-5","usage":{"input_tokens":12}}}}'
      echo '{"type":"stream_event","event":{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"toolu_ts_t2","name":"ToolSearch"}}}'
      echo '{"type":"stream_event","event":{"type":"content_block_stop","index":0}}'
      echo '{"type":"stream_event","event":{"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":5}}}'
      echo '{"type":"stream_event","event":{"type":"message_stop"}}'
      echo '{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_ts_t2","content":"loaded"}]}}'
      echo '{"type":"stream_event","event":{"type":"message_start","message":{"id":"m_t3","model":"claude-sonnet-5","usage":{"input_tokens":14}}}}'
      echo '{"type":"stream_event","event":{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"toolu_ws_t3","name":"WebSearch"}}}'
      echo '{"type":"stream_event","event":{"type":"content_block_stop","index":0}}'
      echo '{"type":"stream_event","event":{"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":6}}}'
      echo '{"type":"stream_event","event":{"type":"message_stop"}}'
      echo '{"type":"user","tool_use_result":{"query":"second search","results":[{"tool_use_id":"srvtoolu_b","content":[{"title":"Second","url":"https://example.com/2"}]}]}}'
      echo '{"type":"stream_event","event":{"type":"message_start","message":{"id":"m_t4","model":"claude-sonnet-5","usage":{"input_tokens":16}}}}'
      echo '{"type":"stream_event","event":{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}}'
      echo '{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Two searches done."}}}'
      echo '{"type":"stream_event","event":{"type":"content_block_stop","index":0}}'
      echo '{"type":"stream_event","event":{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":9}}}'
      echo '{"type":"stream_event","event":{"type":"message_stop"}}'
      echo '{"type":"result","subtype":"success","is_error":false,"result":""}'
      ;;
  esac
done
`
	_, srv, dir := startFakeClaudeBridge(t, script)
	modeFile := filepath.Join(dir, "mode.txt")
	urlFile := filepath.Join(dir, "url.txt")
	t.Setenv("TEST_SEARCH_MODE_FILE", modeFile)
	t.Setenv("TEST_FETCH_URL_FILE", urlFile)
	if err := os.WriteFile(urlFile, []byte("http://public.example/rel"), 0o600); err != nil {
		t.Fatal(err)
	}
	resolveTo(t, map[string]string{"public.example": "93.184.216.34"})
	_ = tun(t, publicSrv)

	st := settings.Load()
	st.SearchFetch = true
	if err := settings.Save(st); err != nil {
		t.Fatal(err)
	}

	call := func(mode string, stream bool, withSearch bool) string {
		t.Helper()
		if err := os.WriteFile(modeFile, []byte(mode), 0o600); err != nil {
			t.Fatal(err)
		}
		tools := ""
		if withSearch {
			tools = `"tools":[{"type":"web_search_20250305","name":"web_search"}],`
		}
		streamVal := "false"
		if stream {
			streamVal = "true"
		}
		body := `{"model":"claude/claude-sonnet-5","max_tokens":100,"stream":` + streamVal + `,` + tools + `"messages":[{"role":"user","content":"ask ` + mode + ` ` + streamVal + `"}]}`
		req, _ := http.NewRequest(http.MethodPost, srv.URL+"/v1/messages", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != 200 {
			t.Fatalf("%s stream=%v: http %d: %s", mode, stream, resp.StatusCode, b)
		}
		return string(b)
	}

	if su := startUsage(Usage{Input: 10, searches: 2}, nil); su.ServerToolUse != nil {
		t.Fatalf("startUsage leaked ServerToolUse into message_start: %+v", su)
	}

	for _, stream := range []bool{false, true} {
		// 1. One WebSearch + one web_fetch card -> web_search_requests = 1.
		beforeRows, _ := searchRows(t)
		raw := call("search_and_fetch", stream, true)
		if !strings.Contains(raw, `"web_search_tool_result"`) || !strings.Contains(raw, `"web_fetch_tool_result"`) {
			t.Fatalf("stream=%v: expected both search and fetch cards in reply:\n%s", stream, raw)
		}
		startU, finalU := extractFinalAnthropicUsage(t, stream, raw)
		if startU != nil {
			if _, has := startU["server_tool_use"]; has {
				t.Fatalf("stream=true: message_start must not carry server_tool_use: %v", startU)
			}
		}
		stu, ok := finalU["server_tool_use"].(map[string]any)
		if !ok || stu["web_search_requests"] != float64(1) {
			t.Fatalf("stream=%v: final usage=%v, want server_tool_use.web_search_requests=1", stream, finalU)
		}
		afterRows, _ := searchRows(t)
		if got := len(afterRows) - len(beforeRows); got != 1 {
			t.Fatalf("stream=%v: search log rows=%d, want 1", stream, got)
		}

		// 2. web_fetch card alone (no WebSearch) -> no server_tool_use.
		rawFetch := call("fetch_only", stream, true)
		if !strings.Contains(rawFetch, `"web_fetch_tool_result"`) {
			t.Fatalf("stream=%v: expected web_fetch card:\n%s", stream, rawFetch)
		}
		_, fetchU := extractFinalAnthropicUsage(t, stream, rawFetch)
		if _, has := fetchU["server_tool_use"]; has {
			t.Fatalf("stream=%v: fetch-only turn must omit server_tool_use, got %v", stream, fetchU)
		}

		// 3. Plain turn with no search -> no server_tool_use.
		rawPlain := call("plain", stream, false)
		_, plainU := extractFinalAnthropicUsage(t, stream, rawPlain)
		if _, has := plainU["server_tool_use"]; has {
			t.Fatalf("stream=%v: plain turn must omit server_tool_use, got %v", stream, plainU)
		}

		// 4. One WebSearch call whose results array holds 2 result objects and
		// 1 commentary string -> web_search_requests = 2.
		beforeMulti, _ := searchRows(t)
		rawMulti := call("multi_in_one", stream, true)
		_, multiU := extractFinalAnthropicUsage(t, stream, rawMulti)
		stuMulti, ok := multiU["server_tool_use"].(map[string]any)
		if !ok || stuMulti["web_search_requests"] != float64(2) {
			t.Fatalf("stream=%v: multi_in_one usage=%v, want server_tool_use.web_search_requests=2", stream, multiU)
		}
		afterMulti, _ := searchRows(t)
		if got := len(afterMulti) - len(beforeMulti); got != 2 {
			t.Fatalf("stream=%v: multi_in_one search log rows=%d, want 2", stream, got)
		}

		// 5. One WebSearch call whose results array holds only an error string
		// -> 0 searches, no server_tool_use in usage.
		beforeErr, _ := searchRows(t)
		rawErr := call("error_only", stream, true)
		_, errU := extractFinalAnthropicUsage(t, stream, rawErr)
		if _, has := errU["server_tool_use"]; has {
			t.Fatalf("stream=%v: error_only WebSearch must omit server_tool_use, got %v", stream, errU)
		}
		afterErr, _ := searchRows(t)
		if got := len(afterErr) - len(beforeErr); got != 0 {
			t.Fatalf("stream=%v: error_only search log rows=%d, want 0", stream, got)
		}

		// 6. Two WebSearch calls across separate messages of one reply (with
		// Claude Code's own ToolSearch in between, hitting begin's inside
		// branch) -> web_search_requests = 2.
		beforeTwo, _ := searchRows(t)
		rawTwo := call("two_calls_across_own_tool", stream, true)
		_, twoU := extractFinalAnthropicUsage(t, stream, rawTwo)
		stuTwo, ok := twoU["server_tool_use"].(map[string]any)
		if !ok || stuTwo["web_search_requests"] != float64(2) {
			t.Fatalf("stream=%v: two_calls_across_own_tool usage=%v, want server_tool_use.web_search_requests=2", stream, twoU)
		}
		afterTwo, _ := searchRows(t)
		if got := len(afterTwo) - len(beforeTwo); got != 2 {
			t.Fatalf("stream=%v: two_calls_across_own_tool search log rows=%d, want 2", stream, got)
		}
	}
}

// An Anthropic passthrough upstream (e.g. DeepSeek's Anthropic API) that
// already sends its own server_tool_use blocks and usage is forwarded byte
// for byte and logged once (#9584).
func TestDeepSeekPassthroughSearchUsageUnchanged(t *testing.T) {
	fresh(t)
	const searchlessReply = `{"id":"m0","type":"message","role":"assistant","model":"deepseek-flash","content":[{"type":"text","text":"Plain reply."}],"stop_reason":"end_turn","usage":{"input_tokens":10,"output_tokens":5}}`
	mode := "search"
	wantStream := strings.Replace(deepSeekNativeStream,
		`{"type":"content_block_delta","index":2,"delta":{"type":"text_delta","text":"Found it."}}`,
		`{"delta":{"text":"Found it.","type":"text_delta"},"index":2,"type":"content_block_delta"}`, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			io.WriteString(w, `{"data":[{"id":"deepseek-flash"}]}`)
			return
		}
		var q struct {
			Stream bool `json:"stream"`
		}
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &q)
		if mode == "plain" {
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, searchlessReply)
			return
		}
		if q.Stream {
			w.Header().Set("Content-Type", "text/event-stream")
			io.WriteString(w, wantStream)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, deepSeekNative)
	}))
	t.Cleanup(srv.Close)
	searchesOn(t, provider.Anthropic, srv.URL)
	save(t, provider.Provider{ID: "ds", Name: "DeepSeek", Key: "k", Anthropic: srv.URL + "/anthropic", Models: []string{"deepseek-flash"}})

	h := New().Handler()
	post := func(body string) string {
		t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		h.ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatalf("http %d: %s", rec.Code, rec.Body.String())
		}
		return rec.Body.String()
	}

	const msgs = `"messages":[{"role":"user","content":"search kangaroo orbit 7781"}],"tools":[{"type":"web_search_20250305","name":"web_search"}]`
	before, _ := searchRows(t)
	if got := post(`{"model":"deepseek-flash","max_tokens":100,` + msgs + `}`); got != deepSeekNative {
		t.Fatalf("whole passthrough modified:\ngot:  %s\nwant: %s", got, deepSeekNative)
	}
	if got := post(`{"model":"deepseek-flash","max_tokens":100,"stream":true,` + msgs + `}`); got != wantStream {
		t.Fatalf("stream passthrough modified:\ngot:  %s\nwant: %s", got, wantStream)
	}
	after, _ := searchRows(t)
	if n := len(after) - len(before); n != 2 {
		t.Fatalf("passthrough search rows=%d, want 2 (1 whole + 1 stream)", n)
	}

	mode = "plain"
	if got := post(`{"model":"deepseek-flash","max_tokens":100,"messages":[{"role":"user","content":"hi"}]}`); got != searchlessReply {
		t.Fatalf("plain passthrough modified:\ngot:  %s\nwant: %s", got, searchlessReply)
	}
}

// A translated self-searching upstream (Responses web_search_call items)
// serving an Anthropic client reports server_tool_use.web_search_requests in
// the Anthropic reply's usage (#9584).
func TestTranslatedSearchUsageToldOnAnthropic(t *testing.T) {
	fresh(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			io.WriteString(w, `{"data":[{"id":"gpt-search"}]}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, responsesNativeStream)
	}))
	t.Cleanup(srv.Close)
	searchesOn(t, provider.Responses, srv.URL)
	save(t, provider.Provider{ID: "oai", Name: "OAI", Key: "k", Responses: srv.URL + "/v1", Models: []string{"gpt-search"}})

	h := New().Handler()
	if su := startUsage(Usage{Input: 10, searches: 2}, nil); su.ServerToolUse != nil {
		t.Fatalf("startUsage leaked ServerToolUse into message_start: %+v", su)
	}

	for _, stream := range []bool{false, true} {
		streamVal := "false"
		if stream {
			streamVal = "true"
		}
		body := `{"model":"oai/gpt-search","max_tokens":100,"stream":` + streamVal + `,"tools":[{"type":"web_search_20250305","name":"web_search"}],"messages":[{"role":"user","content":"find it"}]}`
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		h.ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatalf("stream=%v: http %d: %s", stream, rec.Code, rec.Body.String())
		}
		_, finalU := extractFinalAnthropicUsage(t, stream, rec.Body.String())
		stu, ok := finalU["server_tool_use"].(map[string]any)
		if !ok || stu["web_search_requests"] != float64(2) {
			t.Fatalf("stream=%v: usage=%v, want server_tool_use.web_search_requests=2", stream, finalU)
		}
	}
}
