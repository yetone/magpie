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

const deepseekMissingThinkingErr = "The content[].thinking in the thinking mode must be passed back to the API."

// deepseekThinkingOrderCheck enforces the live-verified api.deepseek.com/anthropic
// rule (2026-12-11, deepseek-flash, 8/8): in thinking mode, a tool_use appearing
// after a server tool result block (web_search_tool_result / web_fetch_tool_result
// / any *_tool_result other than tool_result) without an intervening thinking or
// redacted_thinking block is refused with 400.
func deepseekThinkingOrderCheck(body []byte) string {
	th := gjson.GetBytes(body, "thinking.type").String()
	if th != "enabled" && th != "adaptive" {
		return ""
	}
	for _, msg := range gjson.GetBytes(body, "messages").Array() {
		if msg.Get("role").String() != "assistant" {
			continue
		}
		afterServerResult := false
		for _, blk := range msg.Get("content").Array() {
			typ := blk.Get("type").String()
			switch {
			case typ == "thinking" || typ == "redacted_thinking":
				afterServerResult = false
			case typ == "tool_use":
				if afterServerResult {
					return deepseekMissingThinkingErr
				}
			case strings.HasSuffix(typ, "_tool_result") && typ != "tool_result":
				afterServerResult = true
			}
		}
	}
	return ""
}

func deepseekBlockTypes(body []byte, msgIdx int) []string {
	var out []string
	for _, b := range gjson.GetBytes(body, fmt.Sprintf("messages.%d.content", msgIdx)).Array() {
		out = append(out, b.Get("type").String())
	}
	return out
}

// TestDeepSeekFetchParallelServerBlockOrder covers the round-2 400 regression
// from #9689: DeepSeek emits server_tool_use(web_search) and tool_use(web_fetch)
// in parallel with web_search_tool_result trailing in the same thinking segment.
// blocksCallsLast must keep sealed server blocks in place (like thinking) rather
// than moving web_search_tool_result ahead of tool_use.
func TestDeepSeekFetchParallelServerBlockOrder(t *testing.T) {
	// Round-1 SSE shapes matching real api.deepseek.com/anthropic captures.
	const (
		msgStart  = `event: message_start` + "\n" + `data: {"type":"message_start","message":{"id":"msg_r1","type":"message","role":"assistant","model":"deepseek-flash","content":[],"usage":{"input_tokens":2337,"output_tokens":0}}}`
		msgEnd    = `event: message_delta` + "\n" + `data: {"type":"message_delta","delta":{"stop_reason":"tool_use","stop_sequence":null},"usage":{"output_tokens":109,"server_tool_use":{"web_search_requests":1}}}` + "\n\n" + `event: message_stop` + "\n" + `data: {"type":"message_stop"}`
		searchHit = `[{"type":"web_search_result","title":"Welcome to Python.org","url":"https://www.python.org/","encrypted_content":"DS_ENC_PY_1"}]`
	)
	thinkBlock := func(idx int, text, sig string) string {
		return sse(
			fmt.Sprintf(`event: content_block_start`+"\n"+`data: {"type":"content_block_start","index":%d,"content_block":{"type":"thinking","thinking":"","signature":""}}`, idx),
			fmt.Sprintf(`event: content_block_delta`+"\n"+`data: {"type":"content_block_delta","index":%d,"delta":{"type":"thinking_delta","thinking":%q}}`, idx, text),
			fmt.Sprintf(`event: content_block_delta`+"\n"+`data: {"type":"content_block_delta","index":%d,"delta":{"type":"signature_delta","signature":%q}}`, idx, sig),
			fmt.Sprintf(`event: content_block_stop`+"\n"+`data: {"type":"content_block_stop","index":%d}`, idx),
		)
	}
	textBlock := func(idx int, text string) string {
		return sse(
			fmt.Sprintf(`event: content_block_start`+"\n"+`data: {"type":"content_block_start","index":%d,"content_block":{"type":"text","text":""}}`, idx),
			fmt.Sprintf(`event: content_block_delta`+"\n"+`data: {"type":"content_block_delta","index":%d,"delta":{"type":"text_delta","text":%q}}`, idx, text),
			fmt.Sprintf(`event: content_block_stop`+"\n"+`data: {"type":"content_block_stop","index":%d}`, idx),
		)
	}
	serverSearchBlock := func(idx int) string {
		return sse(
			fmt.Sprintf(`event: content_block_start`+"\n"+`data: {"type":"content_block_start","index":%d,"content_block":{"type":"server_tool_use","id":"call_00_ws1","name":"web_search","input":{},"caller":{"type":"direct"}}}`, idx),
			fmt.Sprintf(`event: content_block_delta`+"\n"+`data: {"type":"content_block_delta","index":%d,"delta":{"type":"input_json_delta","partial_json":"{\"query\":\"Python latest stable release\"}"}}`, idx),
			fmt.Sprintf(`event: content_block_stop`+"\n"+`data: {"type":"content_block_stop","index":%d}`, idx),
		)
	}
	fetchCallBlock := func(idx int) string {
		return sse(
			fmt.Sprintf(`event: content_block_start`+"\n"+`data: {"type":"content_block_start","index":%d,"content_block":{"type":"tool_use","id":"call_01_wf1","name":"web_fetch","input":{}}}`, idx),
			fmt.Sprintf(`event: content_block_delta`+"\n"+`data: {"type":"content_block_delta","index":%d,"delta":{"type":"input_json_delta","partial_json":"{\"url\":\"https://www.python.org/\"}"}}`, idx),
			fmt.Sprintf(`event: content_block_stop`+"\n"+`data: {"type":"content_block_stop","index":%d}`, idx),
		)
	}
	searchResultBlock := func(idx int) string {
		return sse(
			fmt.Sprintf(`event: content_block_start`+"\n"+`data: {"type":"content_block_start","index":%d,"content_block":{"type":"web_search_tool_result","tool_use_id":"call_00_ws1","content":%s}}`, idx, searchHit),
			fmt.Sprintf(`event: content_block_stop`+"\n"+`data: {"type":"content_block_stop","index":%d}`, idx),
		)
	}

	// Order A: [thinking, text, server_tool_use, tool_use(web_fetch), web_search_tool_result]
	round1OrderA := msgStart + "\n\n" +
		thinkBlock(0, "Check Python latest version.", "SIG_1") +
		textBlock(1, "Let me check python.org.") +
		serverSearchBlock(2) +
		fetchCallBlock(3) +
		searchResultBlock(4) +
		msgEnd + "\n\n"

	// Order B: [thinking, text, tool_use(web_fetch), server_tool_use, web_search_tool_result]
	round1OrderB := msgStart + "\n\n" +
		thinkBlock(0, "Check Python latest version.", "SIG_1") +
		textBlock(1, "Let me check python.org.") +
		fetchCallBlock(2) +
		serverSearchBlock(3) +
		searchResultBlock(4) +
		msgEnd + "\n\n"

	// Sequential with a second thinking block after web_search_tool_result:
	// [thinking, text, server_tool_use, web_search_tool_result, thinking, tool_use(web_fetch)]
	round1Sequential := msgStart + "\n\n" +
		thinkBlock(0, "First search for Python.", "SIG_1") +
		textBlock(1, "Searching first.") +
		serverSearchBlock(2) +
		searchResultBlock(3) +
		thinkBlock(4, "Now open python.org to confirm.", "SIG_2") +
		fetchCallBlock(5) +
		msgEnd + "\n\n"

	// Thinking disabled parallel order A:
	// [text, server_tool_use, tool_use(web_fetch), web_search_tool_result]
	round1NoThink := msgStart + "\n\n" +
		textBlock(0, "Checking python.org.") +
		serverSearchBlock(1) +
		fetchCallBlock(2) +
		searchResultBlock(3) +
		msgEnd + "\n\n"

	round2SSE := sse(
		`event: message_start`+"\n"+`data: {"type":"message_start","message":{"id":"msg_r2","type":"message","role":"assistant","model":"deepseek-flash","content":[],"usage":{"input_tokens":2600,"output_tokens":1}}}`,
		`event: content_block_start`+"\n"+`data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
		`event: content_block_delta`+"\n"+`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Python 3.14.2 is the latest stable release."}}`,
		`event: content_block_stop`+"\n"+`data: {"type":"content_block_stop","index":0}`,
		`event: message_delta`+"\n"+`data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":12}}`,
		`event: message_stop`+"\n"+`data: {"type":"message_stop"}`,
	)

	const wsTool = `{"type":"web_search_20250305","name":"web_search","max_uses":5}`
	const clientTool = `{"name":"get_time","description":"Get current time","input_schema":{"type":"object","properties":{}}}`

	cases := []struct {
		name          string
		path          string
		body          string
		round1        string
		anthropicOnly bool
		wantOrder     []string
		wantThinkOn   bool
	}{
		{
			name:        "anthropic kelivo-shape order A (server_tool_use, tool_use, result)",
			path:        "/v1/messages",
			body:        `{"model":"ds/deepseek-flash","max_tokens":6000,"stream":true,"thinking":{"type":"enabled"},"output_config":{"effort":"high"},"tools":[` + wsTool + `,` + clientTool + `],"messages":[{"role":"user","content":"Check Python latest stable release"}]}`,
			round1:      round1OrderA,
			wantOrder:   []string{"thinking", "text", "server_tool_use", "tool_use", "web_search_tool_result"},
			wantThinkOn: true,
		},
		{
			name:        "anthropic kelivo-shape order B (tool_use, server_tool_use, result)",
			path:        "/v1/messages",
			body:        `{"model":"ds/deepseek-flash","max_tokens":6000,"stream":true,"thinking":{"type":"enabled"},"output_config":{"effort":"high"},"tools":[` + wsTool + `,` + clientTool + `],"messages":[{"role":"user","content":"Check Python latest stable release"}]}`,
			round1:      round1OrderB,
			wantOrder:   []string{"thinking", "text", "tool_use", "server_tool_use", "web_search_tool_result"},
			wantThinkOn: true,
		},
		{
			name:        "anthropic sequential (result then thinking2 then tool_use) unchanged",
			path:        "/v1/messages",
			body:        `{"model":"ds/deepseek-flash","max_tokens":6000,"stream":true,"thinking":{"type":"enabled","budget_tokens":4096},"output_config":{"effort":"high"},"tools":[` + wsTool + `,` + clientTool + `],"messages":[{"role":"user","content":"Check Python latest stable release"}]}`,
			round1:      round1Sequential,
			wantOrder:   []string{"thinking", "text", "server_tool_use", "web_search_tool_result", "thinking", "tool_use"},
			wantThinkOn: true,
		},
		{
			name:        "anthropic thinking disabled with client tools",
			path:        "/v1/messages",
			body:        `{"model":"ds/deepseek-flash","max_tokens":6000,"stream":true,"thinking":{"type":"disabled"},"tools":[` + wsTool + `,` + clientTool + `],"messages":[{"role":"user","content":"Check Python latest stable release"}]}`,
			round1:      round1NoThink,
			wantOrder:   []string{"thinking", "text", "server_tool_use", "tool_use", "web_search_tool_result"},
			wantThinkOn: false,
		},
		{
			name:        "anthropic thinking disabled without client tools",
			path:        "/v1/messages",
			body:        `{"model":"ds/deepseek-flash","max_tokens":6000,"stream":true,"thinking":{"type":"disabled"},"tools":[` + wsTool + `],"messages":[{"role":"user","content":"Check Python latest stable release"}]}`,
			round1:      round1NoThink,
			wantOrder:   []string{"thinking", "text", "server_tool_use", "tool_use", "web_search_tool_result"},
			wantThinkOn: false,
		},
		{
			name:        "chat inbound thinking on with client tools order A",
			path:        "/v1/chat/completions",
			body:        `{"model":"ds/deepseek-flash","stream":true,"reasoning_effort":"high","web_search_options":{},"tools":[{"type":"function","function":{"name":"get_time","description":"Get time","parameters":{"type":"object","properties":{}}}}],"messages":[{"role":"user","content":"Check Python latest stable release"}]}`,
			round1:      round1OrderA,
			wantOrder:   []string{"thinking", "text", "server_tool_use", "tool_use", "web_search_tool_result"},
			wantThinkOn: true,
		},
		{
			name:          "responses inbound thinking on with client tools order A",
			path:          "/v1/responses",
			anthropicOnly: true,
			body:          `{"model":"ds/deepseek-flash","stream":true,"reasoning":{"effort":"high"},"tools":[{"type":"web_search"},{"type":"function","name":"get_time","description":"Get time","parameters":{"type":"object","properties":{}}}],"input":"Check Python latest stable release"}`,
			round1:        round1OrderA,
			wantOrder:     []string{"thinking", "text", "server_tool_use", "tool_use", "web_search_tool_result"},
			wantThinkOn:   true,
		},
		{
			name:          "responses inbound thinking off without client tools",
			path:          "/v1/responses",
			anthropicOnly: true,
			body:          `{"model":"ds/deepseek-flash","stream":true,"tools":[{"type":"web_search"}],"input":"Check Python latest stable release"}`,
			round1:        round1NoThink,
			wantOrder:     []string{"thinking", "text", "server_tool_use", "tool_use", "web_search_tool_result"},
			wantThinkOn:   false,
		},
	}

	// the page is public: asked of the test, not of the network's DNS
	answers(t, map[string][]string{"www.python.org": {"151.101.0.223"}})
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var mu sync.Mutex
			var msgBodies [][]byte
			var fetchCalls int
			dp := dsPresetProvider(true)
			if tc.anthropicOnly {
				dp.Chat, dp.Responses = "", ""
			}
			s := newDeepSeekFetchServer(t, func(w http.ResponseWriter, r *http.Request) {
				b, _ := io.ReadAll(r.Body)
				switch r.URL.Path {
				case "/v1/tools/fetch":
					mu.Lock()
					fetchCalls++
					mu.Unlock()
					w.Header().Set("Content-Type", "application/json")
					io.WriteString(w, `{"title":"Welcome to Python.org","content":"# Python\n\nPython 3.14.2 is the latest stable release."}`)
				case "/anthropic/v1/messages":
					mu.Lock()
					msgBodies = append(msgBodies, b)
					round := len(msgBodies)
					mu.Unlock()
					if round == 1 {
						w.Header().Set("Content-Type", "text/event-stream")
						io.WriteString(w, tc.round1)
						return
					}
					if why := deepseekThinkingOrderCheck(b); why != "" {
						w.Header().Set("Content-Type", "application/json")
						w.WriteHeader(http.StatusBadRequest)
						msg, _ := json.Marshal(why)
						fmt.Fprintf(w, `{"type":"error","error":{"type":"invalid_request_error","message":%s}}`, msg)
						return
					}
					w.Header().Set("Content-Type", "text/event-stream")
					io.WriteString(w, round2SSE)
				default:
					http.Error(w, "unexpected path "+r.URL.Path, http.StatusNotFound)
				}
			}, dp)

			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			s.Handler().ServeHTTP(rec, req)

			if rec.Code != http.StatusOK {
				t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
			}
			resp := rec.Body.String()
			if strings.Contains(resp, "event: error") || strings.Contains(resp, deepseekMissingThinkingErr) {
				t.Fatalf("client received mid-stream error:\n%s", resp)
			}
			if !strings.Contains(resp, "Python 3.14.2") {
				t.Fatalf("final answer missing from response:\n%s", resp)
			}

			mu.Lock()
			gotBodies := append([][]byte(nil), msgBodies...)
			gotFetch := fetchCalls
			mu.Unlock()

			if gotFetch != 1 {
				t.Fatalf("fetchCalls = %d, want 1", gotFetch)
			}
			if len(gotBodies) != 2 {
				t.Fatalf("upstream messages rounds = %d, want 2", len(gotBodies))
			}
			r2 := gotBodies[1]
			thType := gjson.GetBytes(r2, "thinking.type").String()
			if tc.wantThinkOn && thType != "enabled" && thType != "adaptive" {
				t.Fatalf("round 2 thinking.type = %q, want enabled/adaptive; body=%s", thType, r2)
			}
			if !tc.wantThinkOn && (thType == "enabled" || thType == "adaptive") {
				t.Fatalf("round 2 thinking.type = %q, want disabled/omitted; body=%s", thType, r2)
			}
			gotOrder := deepseekBlockTypes(r2, 1)
			if strings.Join(gotOrder, ",") != strings.Join(tc.wantOrder, ",") {
				t.Fatalf("round 2 assistant block order = %v, want %v\nbody=%s", gotOrder, tc.wantOrder, r2)
			}
			if !strings.Contains(string(r2), "DS_ENC_PY_1") {
				t.Fatalf("round 2 dropped web_search_tool_result encrypted_content:\n%s", r2)
			}
			if !strings.Contains(gjson.GetBytes(r2, "messages.2.content.0.content").String(), "Python 3.14.2") {
				t.Fatalf("round 2 tool_result missing fetched page content:\n%s", r2)
			}
		})
	}
}

// TestBlocksCallsLastServerBlocksAndOtherUpstreams verifies:
//  1. Sealed server blocks of any type (including non-hardcoded native result
//     types) stay in place after tool_use on DeepSeek's own Anthropic API.
//  2. Text after tool_use is still moved ahead of the first tool_use, both on
//     DeepSeek (alongside server blocks) and on non-DeepSeek Anthropic upstreams.
//  3. Non-DeepSeek Anthropic upstreams (api.anthropic.com, Kimi, relay) produce
//     the exact same bytes as before: ServerBlock parts are omitted and block
//     reordering for tool_use/text is unchanged.
func TestBlocksCallsLastServerBlocksAndOtherUpstreams(t *testing.T) {
	srvUse := json.RawMessage(`{"type":"server_tool_use","id":"call_00_s1","name":"web_search","input":{"query":"q"}}`)
	srvRes := json.RawMessage(`{"type":"web_search_tool_result","tool_use_id":"call_00_s1","content":[{"type":"web_search_result","title":"T","url":"https://docs.example/","encrypted_content":"ENC1"}]}`)
	srvFetchRes := json.RawMessage(`{"type":"web_fetch_tool_result","tool_use_id":"call_00_f1","content":{"type":"web_fetch_result","url":"https://docs.example/"}}`)
	srvCustomRes := json.RawMessage(`{"type":"deepseek_custom_tool_result","tool_use_id":"call_00_c1","content":[]}`)

	// 1. DeepSeek: server blocks of any ServerBlock type stay after tool_use,
	//    while trailing text still moves before the first tool_use.
	ds := dsPresetProvider(true)
	dsReq := &Request{
		MaxTokens: 4096,
		Thinking:  true,
		Messages: []Message{
			{Role: "user", Parts: []Part{{Kind: Text, Text: "check"}}},
			{Role: "assistant", Parts: []Part{
				{Kind: Thinking, Text: "plan", Signature: "SIG1"},
				{Kind: ServerBlock, Sealed: srvUse, SealedBy: sealAnthropic},
				{Kind: ToolCall, ID: "call_01_wf", Name: "web_fetch", Args: json.RawMessage(`{"url":"https://docs.example/"}`)},
				{Kind: ServerBlock, Sealed: srvRes, SealedBy: sealAnthropic},
				{Kind: ServerBlock, Sealed: srvFetchRes, SealedBy: sealAnthropic},
				{Kind: ServerBlock, Sealed: srvCustomRes, SealedBy: sealAnthropic},
				{Kind: Text, Text: "trailing note"},
			}},
			{Role: "user", Parts: []Part{{Kind: ToolResult, CallID: "call_01_wf", Text: "page text"}}},
		},
	}
	gotDS, err := buildFor(ds, provider.Anthropic, dsReq, "deepseek-flash")
	if err != nil {
		t.Fatal(err)
	}
	gotOrder := deepseekBlockTypes(gotDS, 1)
	wantOrder := []string{
		"thinking",
		"server_tool_use",
		"text",
		"tool_use",
		"web_search_tool_result",
		"web_fetch_tool_result",
		"deepseek_custom_tool_result",
	}
	if strings.Join(gotOrder, ",") != strings.Join(wantOrder, ",") {
		t.Fatalf("DeepSeek mixed order = %v, want %v\nbody=%s", gotOrder, wantOrder, gotDS)
	}
	if why := deepseekThinkingOrderCheck(gotDS); why != "" {
		t.Fatalf("DeepSeek rejected built body: %s\nbody=%s", why, gotDS)
	}

	// 2. DeepSeek sequential (no blocks after tool_use): byte-for-byte
	//    unchanged by blocksCallsLast.
	seqReq := &Request{
		MaxTokens: 4096,
		Thinking:  true,
		Messages: []Message{
			{Role: "user", Parts: []Part{{Kind: Text, Text: "check"}}},
			{Role: "assistant", Parts: []Part{
				{Kind: Thinking, Text: "first", Signature: "SIG1"},
				{Kind: Text, Text: "searching"},
				{Kind: ServerBlock, Sealed: srvUse, SealedBy: sealAnthropic},
				{Kind: ServerBlock, Sealed: srvRes, SealedBy: sealAnthropic},
				{Kind: Thinking, Text: "second", Signature: "SIG2"},
				{Kind: ToolCall, ID: "call_01_wf", Name: "web_fetch", Args: json.RawMessage(`{"url":"https://docs.example/"}`)},
			}},
			{Role: "user", Parts: []Part{{Kind: ToolResult, CallID: "call_01_wf", Text: "page text"}}},
		},
	}
	gotSeq, err := buildFor(ds, provider.Anthropic, seqReq, "deepseek-flash")
	if err != nil {
		t.Fatal(err)
	}
	wantSeqOrder := []string{"thinking", "text", "server_tool_use", "web_search_tool_result", "thinking", "tool_use"}
	if got := deepseekBlockTypes(gotSeq, 1); strings.Join(got, ",") != strings.Join(wantSeqOrder, ",") {
		t.Fatalf("DeepSeek sequential order = %v, want %v\nbody=%s", got, wantSeqOrder, gotSeq)
	}

	// 3. Non-DeepSeek Anthropic upstreams: text after tool_use is still moved
	//    ahead of tool_use, and presence of ServerBlock parts leaves the built
	//    request byte-for-byte identical to one without ServerBlock parts.
	makeNonDS := func(withServer bool) *Request {
		parts := []Part{
			{Kind: Thinking, Text: "plan", Signature: "SIG1"},
			{Kind: ToolCall, ID: "toolu_1", Name: "Read", Args: json.RawMessage(`{"path":"a.go"}`)},
			{Kind: Text, Text: "after call"},
		}
		if withServer {
			parts = []Part{
				{Kind: Thinking, Text: "plan", Signature: "SIG1"},
				{Kind: ServerBlock, Sealed: srvUse, SealedBy: sealAnthropic},
				{Kind: ToolCall, ID: "toolu_1", Name: "Read", Args: json.RawMessage(`{"path":"a.go"}`)},
				{Kind: ServerBlock, Sealed: srvRes, SealedBy: sealAnthropic},
				{Kind: Text, Text: "after call"},
			}
		}
		return &Request{
			MaxTokens: 4096,
			Thinking:  true,
			Messages: []Message{
				{Role: "user", Parts: []Part{{Kind: Text, Text: "read a.go"}}},
				{Role: "assistant", Parts: parts},
				{Role: "user", Parts: []Part{{Kind: ToolResult, CallID: "toolu_1", Text: "package main"}}},
			},
		}
	}
	for _, p := range []provider.Provider{
		{ID: "anthropic-key", Key: "k", Anthropic: "https://api.anthropic.com"},
		{ID: "kimi", Key: "k", Anthropic: "https://api.moonshot.ai/anthropic"},
		{ID: "relay", Key: "k", Anthropic: "https://relay.example/deepseek/anthropic"},
	} {
		withSrv, err := buildFor(p, provider.Anthropic, makeNonDS(true), "claude-sonnet-4-6")
		if err != nil {
			t.Fatal(err)
		}
		withoutSrv, err := buildFor(p, provider.Anthropic, makeNonDS(false), "claude-sonnet-4-6")
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(withSrv, withoutSrv) {
			t.Errorf("%s: request bytes changed when ServerBlock parts were present\nwith:    %s\nwithout: %s", p.ID, withSrv, withoutSrv)
		}
		got := deepseekBlockTypes(withoutSrv, 1)
		want := []string{"thinking", "text", "tool_use"}
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Errorf("%s: text after tool_use was not moved before tool_use: got %v, want %v\nbody=%s", p.ID, got, want, withoutSrv)
		}
	}
}
