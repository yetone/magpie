package gateway

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// A chat-only plugin (Cursor) streams top-level magpie_search chunks ahead of
// its answer text when the host advertises magpie.searchCards. Responses
// replies render each as a completed web_search_call with action
// (query/queries/sources) before the message and zero bare fallback items;
// Anthropic replies render server_tool_use + web_search_tool_result pairs
// before text and attach web_search_result_location citations with cited_text
// to lines naming a hit URL; next-turn history replay (Responses, standard
// Anthropic, and Kelivo's srvtoolu_ search_web client tool shape) strips the
// cards before forwarding to the plugin.
func TestChatSearchCardsResponsesAndAnthropic(t *testing.T) {
	var mu sync.Mutex
	var lastReq []byte
	var emitCards atomic.Bool
	emitCards.Store(true)

	pid := besideFakePlugin(t, "cursor-cards", true, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		lastReq = append([]byte(nil), b...)
		mu.Unlock()
		var q struct {
			Stream bool `json:"stream"`
		}
		_ = json.Unmarshal(b, &q)
		w.Header().Set("Content-Type", "text/event-stream")
		if !emitCards.Load() {
			io.WriteString(w, sse(
				`data: {"id":"c2","object":"chat.completion.chunk","created":2,"model":"fake-1","choices":[{"index":0,"delta":{"role":"assistant","content":"Follow up ok."},"finish_reason":null}]}`,
				`data: {"id":"c2","object":"chat.completion.chunk","created":2,"model":"fake-1","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":80,"completion_tokens":8,"total_tokens":88,"prompt_tokens_details":{"cached_tokens":0,"cache_write_tokens":0}}}`,
				`data: [DONE]`))
			return
		}
		io.WriteString(w, sse(
			`data: {"id":"c1","object":"chat.completion.chunk","created":1,"model":"fake-1","choices":[{"index":0,"delta":{"role":"assistant","content":""},"finish_reason":null}]}`,
			`data: {"id":"c1","object":"chat.completion.chunk","created":1,"model":"fake-1","choices":[],"magpie_search":{"query":"go 1.25","hits":[{"title":"Go 1.25","url":"https://go.dev/doc/go1.25","cited_text":"Go 1.25 introduces container-aware GOMAXPROCS."},{"title":"No URL","url":"","cited_text":"dropped"}]}}`,
			`data: {"id":"c1","object":"chat.completion.chunk","created":1,"model":"fake-1","choices":[],"magpie_search":{"query":"go 1.25 empty","hits":[]}}`,
			`data: {"id":"c1","object":"chat.completion.chunk","created":1,"model":"fake-1","choices":[],"magpie_search":{"query":"   ","hits":[{"title":"Drop","url":""}]}}`,
			`data: {"id":"c1","object":"chat.completion.chunk","created":1,"model":"fake-1","choices":[{"index":0,"delta":{"content":"See https://go.dev/doc/go1.25 for details.\nSecond line."},"finish_reason":null}]}`,
			`data: {"id":"c1","object":"chat.completion.chunk","created":1,"model":"fake-1","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":120,"completion_tokens":18,"total_tokens":138,"prompt_tokens_details":{"cached_tokens":80,"cache_write_tokens":0},"magpie_searches":2}}`,
			`data: [DONE]`))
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
	seenReq := func() string {
		mu.Lock()
		defer mu.Unlock()
		return string(lastReq)
	}

	model := pid + "/fake-1"
	var savedResponsesOutput []any
	var savedAnthropicContent []any

	// 1. Responses inbound (whole and stream)
	for _, stream := range []bool{false, true} {
		before := len(rowsNow())
		raw := call("/v1/responses", fmt.Sprintf(`{"model":%q,"stream":%t,"input":"what is in go 1.25","tools":[{"type":"web_search"}]}`, model, stream))
		if got := len(rowsNow()) - before; got != 2 {
			t.Fatalf("responses stream=%t: search rows=%d, want 2", stream, got)
		}
		resObj, events := parseResponsesFinalAndEvents(t, stream, raw)
		output, _ := resObj["output"].([]any)
		var wsItems []map[string]any
		msgIdx := -1
		for i, it := range output {
			m, _ := it.(map[string]any)
			switch m["type"] {
			case "web_search_call":
				if msgIdx >= 0 {
					t.Fatalf("responses stream=%t: web_search_call after message: %v", stream, output)
				}
				wsItems = append(wsItems, m)
			case "message":
				msgIdx = i
			}
		}
		if len(wsItems) != 2 {
			t.Fatalf("responses stream=%t: got %d web_search_call items, want 2: %v", stream, len(wsItems), output)
		}
		if msgIdx < 2 {
			t.Fatalf("responses stream=%t: message index=%d, want >= 2 (after both search cards): %v", stream, msgIdx, output)
		}
		// Card 1: query + 1 source (empty URL dropped)
		act0, _ := wsItems[0]["action"].(map[string]any)
		if act0 == nil || act0["type"] != "search" || act0["query"] != "go 1.25" {
			t.Fatalf("responses stream=%t: card 0 action=%v", stream, wsItems[0])
		}
		src0, _ := act0["sources"].([]any)
		if len(src0) != 1 || src0[0].(map[string]any)["url"] != "https://go.dev/doc/go1.25" {
			t.Fatalf("responses stream=%t: card 0 sources=%v", stream, src0)
		}
		// Card 2: query + empty sources
		act1, _ := wsItems[1]["action"].(map[string]any)
		if act1 == nil || act1["type"] != "search" || act1["query"] != "go 1.25 empty" {
			t.Fatalf("responses stream=%t: card 1 action=%v", stream, wsItems[1])
		}
		src1, _ := act1["sources"].([]any)
		if len(src1) != 0 {
			t.Fatalf("responses stream=%t: card 1 sources=%v, want empty", stream, src1)
		}
		if stream {
			// Verify search done events arrive before text delta events, and no bare web_search_call is emitted
			lastSearchDone, firstTextDelta := -1, -1
			doneCount := 0
			for i, ev := range events {
				if ev["type"] == "response.output_item.done" {
					if it, _ := ev["item"].(map[string]any); it["type"] == "web_search_call" {
						doneCount++
						lastSearchDone = i
						if _, hasAction := it["action"]; !hasAction {
							t.Fatalf("responses stream: unexpected bare web_search_call without action: %v", it)
						}
					}
				}
				if ev["type"] == "response.output_text.delta" && firstTextDelta < 0 {
					firstTextDelta = i
				}
			}
			if doneCount != 2 || lastSearchDone < 0 || firstTextDelta <= lastSearchDone {
				t.Fatalf("responses stream order bad: doneCount=%d lastSearchDone=%d firstTextDelta=%d", doneCount, lastSearchDone, firstTextDelta)
			}
		}
		savedResponsesOutput = output
	}

	// 2. Anthropic inbound (whole and stream): cards + web_search_result_location citations with cited_text
	for _, stream := range []bool{false, true} {
		before := len(rowsNow())
		raw := call("/v1/messages", fmt.Sprintf(`{"model":%q,"max_tokens":128,"stream":%t,"messages":[{"role":"user","content":"what is in go 1.25"}],"tools":[{"type":"web_search_20250305","name":"web_search"}]}`, model, stream))
		if got := len(rowsNow()) - before; got != 2 {
			t.Fatalf("anthropic stream=%t: search rows=%d, want 2", stream, got)
		}
		_, u := extractFinalAnthropicUsage(t, stream, raw)
		stu, _ := u["server_tool_use"].(map[string]any)
		if stu == nil || stu["web_search_requests"] != float64(2) {
			t.Fatalf("anthropic stream=%t: usage=%v, want web_search_requests=2", stream, u)
		}
		if _, leak := u["magpie_searches"]; leak {
			t.Fatalf("anthropic stream=%t: leaked magpie_searches: %v", stream, u)
		}
		content := extractAnthropicContent(t, stream, raw)
		var uses, results, texts []map[string]any
		firstTextIdx, lastCardIdx := -1, -1
		for i, item := range content {
			m, _ := item.(map[string]any)
			switch m["type"] {
			case "server_tool_use":
				uses = append(uses, m)
				lastCardIdx = i
			case "web_search_tool_result":
				results = append(results, m)
				lastCardIdx = i
			case "text":
				texts = append(texts, m)
				if firstTextIdx < 0 {
					firstTextIdx = i
				}
			}
		}
		if len(uses) != 2 || len(results) != 2 {
			t.Fatalf("anthropic stream=%t: uses=%d results=%d, want 2/2: %v", stream, len(uses), len(results), content)
		}
		if firstTextIdx <= lastCardIdx {
			t.Fatalf("anthropic stream=%t: text before cards: firstTextIdx=%d lastCardIdx=%d", stream, firstTextIdx, lastCardIdx)
		}
		if uses[0]["name"] != "web_search" || !strings.HasPrefix(fmt.Sprint(uses[0]["id"]), "srvtoolu_") {
			t.Fatalf("anthropic stream=%t: bad server_tool_use[0]: %v", stream, uses[0])
		}
		if in0, _ := uses[0]["input"].(map[string]any); in0["query"] != "go 1.25" {
			t.Fatalf("anthropic stream=%t: server_tool_use[0] input=%v", stream, uses[0]["input"])
		}
		if in1, _ := uses[1]["input"].(map[string]any); in1["query"] != "go 1.25 empty" {
			t.Fatalf("anthropic stream=%t: server_tool_use[1] input=%v", stream, uses[1]["input"])
		}
		res0, _ := results[0]["content"].([]any)
		if len(res0) != 1 || res0[0].(map[string]any)["url"] != "https://go.dev/doc/go1.25" {
			t.Fatalf("anthropic stream=%t: web_search_tool_result[0]=%v", stream, results[0])
		}
		// Citation check: text block naming https://go.dev/doc/go1.25 must carry web_search_result_location with cited_text
		foundCite := false
		for _, tb := range texts {
			cites, _ := tb["citations"].([]any)
			for _, c := range cites {
				cm, _ := c.(map[string]any)
				if cm["type"] == "web_search_result_location" &&
					cm["url"] == "https://go.dev/doc/go1.25" &&
					cm["title"] == "Go 1.25" &&
					cm["cited_text"] == "Go 1.25 introduces container-aware GOMAXPROCS." {
					foundCite = true
				}
			}
		}
		if !foundCite {
			t.Fatalf("anthropic stream=%t: missing web_search_result_location citation with cited_text in texts=%v", stream, texts)
		}
		if !stream {
			savedAnthropicContent = content
		}
	}

	// 3. Next-turn history stripping across all three client replay shapes
	emitCards.Store(false)

	// 3a. Responses turn 2 replaying web_search_call items with action
	inResp := append([]any{map[string]any{"role": "user", "content": "what is in go 1.25"}}, savedResponsesOutput...)
	inResp = append(inResp, map[string]any{"role": "user", "content": "tell me more"})
	respTurn2, _ := json.Marshal(map[string]any{"model": model, "stream": false, "input": inResp, "tools": []any{map[string]any{"type": "web_search"}}})
	_ = call("/v1/responses", string(respTurn2))
	gotResp := seenReq()
	for _, banned := range []string{"web_search_call", "go 1.25 empty", "tool_calls"} {
		if strings.Contains(gotResp, banned) {
			t.Fatalf("responses turn 2 leaked %q to plugin: %s", banned, gotResp)
		}
	}
	if !strings.Contains(gotResp, "tell me more") {
		t.Fatalf("responses turn 2 lost follow-up prompt: %s", gotResp)
	}

	// 3b. Anthropic turn 2 replaying standard server_tool_use + web_search_tool_result
	anthTurn2, _ := json.Marshal(map[string]any{
		"model": model, "max_tokens": 64, "stream": false,
		"messages": []any{
			map[string]any{"role": "user", "content": "what is in go 1.25"},
			map[string]any{"role": "assistant", "content": savedAnthropicContent},
			map[string]any{"role": "user", "content": "follow up standard"},
		},
		"tools": []any{map[string]any{"type": "web_search_20250305", "name": "web_search"}},
	})
	_ = call("/v1/messages", string(anthTurn2))
	gotAnth := seenReq()
	for _, banned := range []string{"server_tool_use", "web_search_tool_result", "go 1.25 empty", "tool_calls"} {
		if strings.Contains(gotAnth, banned) {
			t.Fatalf("anthropic turn 2 leaked %q to plugin: %s", banned, gotAnth)
		}
	}
	if !strings.Contains(gotAnth, "follow up standard") {
		t.Fatalf("anthropic turn 2 lost follow-up prompt: %s", gotAnth)
	}

	// 3c. Anthropic turn 2 replaying Kelivo's shape (srvtoolu_ tool_use named search_web + tool_result)
	// alongside a real client tool call (toolu_client1) that must stay.
	kelivoID := fmt.Sprint(savedAnthropicContent[0].(map[string]any)["id"])
	kelivoTurn2, _ := json.Marshal(map[string]any{
		"model": model, "max_tokens": 64, "stream": false,
		"messages": []any{
			map[string]any{"role": "user", "content": "what is in go 1.25"},
			map[string]any{"role": "assistant", "content": []any{
				map[string]any{"type": "tool_use", "id": kelivoID, "name": "search_web", "input": map[string]any{"query": "go 1.25"}},
				map[string]any{"type": "tool_use", "id": "toolu_client1", "name": "read_file", "input": map[string]any{"path": "a.txt"}},
			}},
			map[string]any{"role": "user", "content": []any{
				map[string]any{"type": "tool_result", "tool_use_id": kelivoID, "content": "KELIVO_CARD_PAYLOAD"},
				map[string]any{"type": "tool_result", "tool_use_id": "toolu_client1", "content": "REAL_TOOL_OUTPUT"},
			}},
			map[string]any{"role": "assistant", "content": "See https://go.dev/doc/go1.25 for details."},
			map[string]any{"role": "user", "content": "follow up kelivo"},
		},
		"tools": []any{
			map[string]any{"type": "web_search_20250305", "name": "web_search"},
			map[string]any{"name": "read_file", "description": "read", "input_schema": map[string]any{"type": "object"}},
		},
	})
	_ = call("/v1/messages", string(kelivoTurn2))
	gotKelivo := seenReq()
	for _, banned := range []string{kelivoID, "search_web", "KELIVO_CARD_PAYLOAD"} {
		if strings.Contains(gotKelivo, banned) {
			t.Fatalf("kelivo anthropic turn 2 leaked %q to plugin: %s", banned, gotKelivo)
		}
	}
	for _, kept := range []string{"toolu_client1", "REAL_TOOL_OUTPUT", "follow up kelivo"} {
		if !strings.Contains(gotKelivo, kept) {
			t.Fatalf("kelivo anthropic turn 2 dropped %q: %s", kept, gotKelivo)
		}
	}
}

// When magpie_search cards and usage.magpie_searches disagree, searchTally
// takes max(cards, magpie_searches):
//   - 2 cards + magpie_searches: 1 -> translated log rows, Anthropic
//     web_search_requests, and Responses web_search_call count are all 2.
//   - 1 card + magpie_searches: 2 -> translated log rows and Anthropic count are
//     2, and Responses emits 1 rich web_search_call + 1 bare fallback item = 2.
func TestChatSearchCardsCountMismatchConsistency(t *testing.T) {
	var cardsN, toldN atomic.Int32
	pid := besideFakePlugin(t, "cursor-mismatch", true, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		lines := []string{
			`data: {"id":"cm","object":"chat.completion.chunk","created":1,"model":"fake-1","choices":[{"index":0,"delta":{"role":"assistant","content":""},"finish_reason":null}]}`,
		}
		for i := range int(cardsN.Load()) {
			lines = append(lines, fmt.Sprintf(`data: {"id":"cm","object":"chat.completion.chunk","created":1,"model":"fake-1","choices":[],"magpie_search":{"query":"q%d","hits":[{"title":"T%d","url":"https://t%d.invalid"}]}}`, i+1, i+1, i+1))
		}
		lines = append(lines,
			`data: {"id":"cm","object":"chat.completion.chunk","created":1,"model":"fake-1","choices":[{"index":0,"delta":{"content":"Answer."},"finish_reason":null}]}`,
			fmt.Sprintf(`data: {"id":"cm","object":"chat.completion.chunk","created":1,"model":"fake-1","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":50,"completion_tokens":5,"total_tokens":55,"prompt_tokens_details":{"cached_tokens":0,"cache_write_tokens":0},"magpie_searches":%d}}`, toldN.Load()),
			`data: [DONE]`,
		)
		io.WriteString(w, sse(lines...))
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
	rowsNow := func() int {
		rows, _ := searchRows(t)
		return len(rows)
	}
	model := pid + "/fake-1"

	cases := []struct {
		name               string
		cards, told, want  int
		wantRich, wantBare int
	}{
		{"more cards than magpie_searches", 2, 1, 2, 2, 0},
		{"fewer cards than magpie_searches", 1, 2, 2, 1, 1},
	}
	for _, tc := range cases {
		cardsN.Store(int32(tc.cards))
		toldN.Store(int32(tc.told))
		for _, stream := range []bool{false, true} {
			// Anthropic
			before := rowsNow()
			rawA := call("/v1/messages", fmt.Sprintf(`{"model":%q,"max_tokens":64,"stream":%t,"messages":[{"role":"user","content":"search"}],"tools":[{"type":"web_search_20250305","name":"web_search"}]}`, model, stream))
			if got := rowsNow() - before; got != tc.want {
				t.Fatalf("%s anthropic stream=%t: search rows=%d, want %d", tc.name, stream, got, tc.want)
			}
			_, u := extractFinalAnthropicUsage(t, stream, rawA)
			stu, _ := u["server_tool_use"].(map[string]any)
			if stu == nil || stu["web_search_requests"] != float64(tc.want) {
				t.Fatalf("%s anthropic stream=%t: web_search_requests=%v, want %d", tc.name, stream, u, tc.want)
			}

			// Responses
			before = rowsNow()
			rawR := call("/v1/responses", fmt.Sprintf(`{"model":%q,"stream":%t,"input":"search","tools":[{"type":"web_search"}]}`, model, stream))
			if got := rowsNow() - before; got != tc.want {
				t.Fatalf("%s responses stream=%t: search rows=%d, want %d", tc.name, stream, got, tc.want)
			}
			resObj, _ := parseResponsesFinalAndEvents(t, stream, rawR)
			rich, bare := 0, 0
			for _, it := range resObj["output"].([]any) {
				m, _ := it.(map[string]any)
				if m["type"] != "web_search_call" {
					continue
				}
				if _, ok := m["action"]; ok {
					rich++
				} else {
					bare++
				}
			}
			if rich != tc.wantRich || bare != tc.wantBare {
				t.Fatalf("%s responses stream=%t: rich=%d bare=%d, want %d/%d: %v", tc.name, stream, rich, bare, tc.wantRich, tc.wantBare, resObj["output"])
			}
		}
	}
}

// On Chat->Chat passthrough, chatTidy strips standalone magpie_search chunks
// along with their trailing blank line so the relayed stream matches the
// clean stream byte-for-byte (with zero extra or missing blank lines), while
// searchTally still logs the searches and usage.magpie_searches is preserved.
// Streams without magpie_search pass byte-for-byte unchanged, mixed chunks
// drop only magpie_search, chatWhole defensively strips top-level magpie_search,
// and translated Chat inbound draws no search cards.
func TestChatSearchCardsPassthroughByteForByteAndWhole(t *testing.T) {
	roleLine := `data: {"id":"c1","object":"chat.completion.chunk","created":1,"model":"fake-1","choices":[{"index":0,"delta":{"role":"assistant","content":""},"finish_reason":null}]}`
	search1 := `data: {"id":"c1","object":"chat.completion.chunk","created":1,"model":"fake-1","choices":[],"magpie_search":{"query":"go 1.25","hits":[{"title":"Go 1.25","url":"https://go.dev/doc/go1.25","cited_text":"snippet"}]}}`
	search2 := `data: {"id":"c1","object":"chat.completion.chunk","created":1,"model":"fake-1","choices":[],"magpie_search":{"query":"go 1.25 more","hits":[]}}`
	textLine := `data: {"id":"c1","object":"chat.completion.chunk","created":1,"model":"fake-1","choices":[{"index":0,"delta":{"content":"Answer."},"finish_reason":null}]}`
	stopWithSearches := `data: {"id":"c1","object":"chat.completion.chunk","created":1,"model":"fake-1","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":120,"completion_tokens":18,"total_tokens":138,"prompt_tokens_details":{"cached_tokens":80,"cache_write_tokens":0},"magpie_searches":2}}`
	stopNoSearches := `data: {"id":"c1","object":"chat.completion.chunk","created":1,"model":"fake-1","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":120,"completion_tokens":18,"total_tokens":138,"prompt_tokens_details":{"cached_tokens":80,"cache_write_tokens":0}}}`

	streamWithCards := sse(roleLine, search1, search2, textLine, stopWithSearches, `data: [DONE]`)
	wantStripped := sse(roleLine, textLine, stopWithSearches, `data: [DONE]`)
	streamWithoutCards := sse(roleLine, textLine, stopNoSearches, `data: [DONE]`)

	var mode atomic.Int32
	pid := besideFakePlugin(t, "cursor-relay", true, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch mode.Load() {
		case 0:
			w.Header().Set("Content-Type", "text/event-stream")
			io.WriteString(w, streamWithCards)
		case 1:
			w.Header().Set("Content-Type", "text/event-stream")
			io.WriteString(w, streamWithoutCards)
		case 2:
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"id":"c1","object":"chat.completion","created":1,"model":"fake-1","choices":[{"index":0,"message":{"role":"assistant","content":"Whole."},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15},"magpie_search":{"query":"leaked","hits":[]}}`)
		}
	}))

	h := New().Handler()
	model := pid + "/fake-1"
	post := func(body string) string {
		t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("chat passthrough: %d %s", rec.Code, rec.Body.String())
		}
		return rec.Body.String()
	}

	// 1. Passthrough WITH magpie_search chunks: byte-for-byte equal to clean SSE + 2 logged search rows
	wantGatewayWith := strings.ReplaceAll(wantStripped, `"model":"fake-1"`, fmt.Sprintf(`"model":%q`, model))
	wantGatewayWithout := strings.ReplaceAll(streamWithoutCards, `"model":"fake-1"`, fmt.Sprintf(`"model":%q`, model))
	rowsBefore, _ := searchRows(t)
	mode.Store(0)
	gotWith := post(fmt.Sprintf(`{"model":%q,"stream":true,"web_search_options":{},"messages":[{"role":"user","content":"search"}]}`, model))
	if gotWith != wantGatewayWith {
		t.Fatalf("passthrough with magpie_search mismatch:\ngot:  %q\nwant: %q", gotWith, wantGatewayWith)
	}
	rowsAfter, _ := searchRows(t)
	if len(rowsAfter)-len(rowsBefore) != 2 {
		t.Fatalf("passthrough logged %d search rows, want 2", len(rowsAfter)-len(rowsBefore))
	}

	// 2. Passthrough WITHOUT magpie_search chunks: byte-for-byte equal
	mode.Store(1)
	gotWithout := post(fmt.Sprintf(`{"model":%q,"stream":true,"messages":[{"role":"user","content":"hi"}]}`, model))
	if gotWithout != wantGatewayWithout {
		t.Fatalf("passthrough without magpie_search mismatch:\ngot:  %q\nwant: %q", gotWithout, wantGatewayWithout)
	}

	// 3. chatWhole defensive strip on non-streaming Chat passthrough (direct + HTTP)
	wholeWithSearch := `{"id":"c1","object":"chat.completion","created":1,"model":"fake-1","choices":[{"index":0,"message":{"role":"assistant","content":"Whole."},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15},"magpie_search":{"query":"leaked","hits":[]}}`
	var cw chatWhole
	cw.write([]byte(wholeWithSearch))
	gotWhole := string(cw.flush())
	if strings.Contains(gotWhole, "magpie_search") {
		t.Fatalf("chatWhole leaked magpie_search: %s", gotWhole)
	}
	var wholeObj map[string]any
	if err := json.Unmarshal([]byte(gotWhole), &wholeObj); err != nil || len(wholeObj["choices"].([]any)) != 1 {
		t.Fatalf("chatWhole malformed JSON: %v %s", err, gotWhole)
	}
	wholeClean := `{"id":"c1","object":"chat.completion","created":1,"model":"fake-1","choices":[{"index":0,"message":{"role":"assistant","content":"Whole."},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15}}`
	var cwClean chatWhole
	cwClean.write([]byte(wholeClean))
	if gotClean := string(cwClean.flush()); gotClean != wholeClean {
		t.Fatalf("chatWhole altered clean reply:\ngot:  %q\nwant: %q", gotClean, wholeClean)
	}
	scriptedOn(t, "whole-chat", provider.Chat, &scripted{replies: []reply{{200, "application/json", wholeWithSearch}}})
	recWhole := httptest.NewRecorder()
	h.ServeHTTP(recWhole, httptest.NewRequest(http.MethodPost, "/v1/chat/completions",
		strings.NewReader(`{"model":"whole-chat/fake-1","stream":false,"messages":[{"role":"user","content":"hi"}]}`)))
	if recWhole.Code != http.StatusOK || strings.Contains(recWhole.Body.String(), "magpie_search") || !strings.Contains(recWhole.Body.String(), `"Whole."`) {
		t.Fatalf("HTTP whole passthrough: %d %s", recWhole.Code, recWhole.Body.String())
	}

	// 4. Split-write boundary test on chatTidy (including splitting right between data: line and its blank line,
	//    and a mixed chunk carrying both magpie_search and choices)
	var tidy chatTidy
	var out []byte
	for i := 0; i < len(streamWithCards); i += 7 {
		out = append(out, tidy.write([]byte(streamWithCards[i:min(i+7, len(streamWithCards))]))...)
	}
	out = append(out, tidy.flush()...)
	if string(out) != wantStripped {
		t.Fatalf("chatTidy split writes mismatch:\ngot:  %q\nwant: %q", string(out), wantStripped)
	}
	// Split right between the dropped magpie_search line and its trailing blank line
	var tidyBoundary chatTidy
	var bout []byte
	bout = append(bout, tidyBoundary.write([]byte(roleLine+"\n\n"+search1+"\n"))...)
	bout = append(bout, tidyBoundary.write([]byte("\n"+textLine+"\n\n"))...)
	bout = append(bout, tidyBoundary.flush()...)
	if wantBoundary := roleLine + "\n\n" + textLine + "\n\n"; string(bout) != wantBoundary {
		t.Fatalf("chatTidy boundary blank-line split mismatch:\ngot:  %q\nwant: %q", string(bout), wantBoundary)
	}
	mixed := "data: {\"id\":\"c1\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"Hi\"}}],\"magpie_search\":{\"query\":\"q\",\"hits\":[]}}\n\n"
	var tidyMixed chatTidy
	mixedOut := string(tidyMixed.write([]byte(mixed))) + string(tidyMixed.flush())
	if strings.Contains(mixedOut, "magpie_search") || !strings.Contains(mixedOut, `"content":"Hi"`) || !strings.HasSuffix(mixedOut, "\n\n") {
		t.Fatalf("chatTidy mixed chunk bad: %q", mixedOut)
	}

	// 5. chatDecoder flushes held thought-tag lead before KSearch, and translated Chat encoder ignores KSearch
	var dec chatDecoder
	var evs []Event
	_ = dec.decode(`{"id":"c1","choices":[{"index":0,"delta":{"content":"<th"}}]}`, func(ev Event) { evs = append(evs, ev) })
	_ = dec.decode(`{"id":"c1","choices":[],"magpie_search":{"query":"q","hits":[{"title":"T","url":"https://t.invalid"}]}}`, func(ev Event) { evs = append(evs, ev) })
	var kinds []EventKind
	for _, ev := range evs {
		kinds = append(kinds, ev.Kind)
	}
	if len(kinds) != 3 || kinds[0] != KStart || kinds[1] != KText || kinds[2] != KSearch {
		t.Fatalf("chatDecoder flush order = %v, want [KStart KText KSearch]", kinds)
	}
	if shownTo(provider.Chat, Event{Kind: KSearch}) {
		t.Fatalf("shownTo(Chat, KSearch) = true, want false")
	}
	rec := httptest.NewRecorder()
	enc := &chatEncoder{w: &sseWriter{w: rec, f: rec}, model: "fake-1"}
	enc.event(Event{Kind: KStart, MsgID: "c1", Model: "fake-1"})
	enc.event(Event{Kind: KSearch, Text: "q", Hits: []Hit{{Title: "T", URL: "https://t.invalid"}}})
	enc.event(Event{Kind: KText, Text: "Hi"})
	enc.event(Event{Kind: KStop, Stop: "end_turn"})
	enc.finish()
	if strings.Contains(rec.Body.String(), "magpie_search") || strings.Contains(rec.Body.String(), "https://t.invalid") {
		t.Fatalf("translated Chat encoder drew search card: %s", rec.Body.String())
	}
}

// extractAnthropicContent returns the final assistant content blocks from a
// whole or streamed Anthropic Messages reply.
func extractAnthropicContent(t *testing.T, stream bool, raw string) []any {
	t.Helper()
	if !stream {
		var m struct {
			Content []any `json:"content"`
		}
		if err := json.Unmarshal([]byte(raw), &m); err != nil {
			t.Fatalf("unmarshal whole anthropic reply: %v\n%s", err, raw)
		}
		return m.Content
	}
	blocks := map[int]map[string]any{}
	var order []int
	var inputJSON = map[int]*strings.Builder{}
	for _, line := range strings.Split(raw, "\n") {
		data, ok := strings.CutPrefix(line, "data: ")
		if !ok {
			continue
		}
		var ev map[string]any
		if json.Unmarshal([]byte(data), &ev) != nil {
			continue
		}
		switch ev["type"] {
		case "content_block_start":
			idx := int(ev["index"].(float64))
			cb := ev["content_block"].(map[string]any)
			blocks[idx] = cb
			order = append(order, idx)
			if cb["type"] == "server_tool_use" {
				inputJSON[idx] = &strings.Builder{}
			}
		case "content_block_delta":
			idx := int(ev["index"].(float64))
			cb := blocks[idx]
			delta := ev["delta"].(map[string]any)
			switch delta["type"] {
			case "text_delta":
				cb["text"] = fmt.Sprint(cb["text"]) + fmt.Sprint(delta["text"])
			case "input_json_delta":
				if sb := inputJSON[idx]; sb != nil {
					sb.WriteString(fmt.Sprint(delta["partial_json"]))
				}
			case "citations_delta":
				cites, _ := cb["citations"].([]any)
				cb["citations"] = append(cites, delta["citation"])
			}
		case "content_block_stop":
			idx := int(ev["index"].(float64))
			if sb := inputJSON[idx]; sb != nil && sb.Len() > 0 {
				var inp map[string]any
				if json.Unmarshal([]byte(sb.String()), &inp) == nil {
					blocks[idx]["input"] = inp
				}
			}
		}
	}
	out := make([]any, 0, len(order))
	for _, idx := range order {
		out = append(out, blocks[idx])
	}
	return out
}
