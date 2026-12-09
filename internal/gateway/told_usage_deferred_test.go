package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
	"github.com/yetone/magpie/internal/usage"
)

type deferredExpect struct {
	ownInput, ownRead, ownWrite, ownWrite1h, ownOutput int
	defInput, defRead, defWrite, defWrite1h, defOutput int
	hasDeferred                                        bool
}

func callAllThreeProtocols(t *testing.T, h http.Handler, model string, stream bool, withSearch bool) (anthRaw, chatRaw, respRaw string) {
	t.Helper()
	send := func(path, body string) string {
		t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("x-api-key", Token)
		req.RemoteAddr = "127.0.0.1:12345"
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s stream=%t: %d %s", path, stream, rec.Code, rec.Body.String())
		}
		return rec.Body.String()
	}
	anthTools := ""
	chatSearch := ""
	respTools := ""
	if withSearch {
		anthTools = `,"tools":[{"type":"web_search_20250305","name":"web_search"}]`
		chatSearch = `,"web_search_options":{}`
		respTools = `,"tools":[{"type":"web_search"}]`
	}
	anthRaw = send("/v1/messages", fmt.Sprintf(`{"model":%q,"max_tokens":128,"stream":%t,"messages":[{"role":"user","content":"check status"}]%s}`, model, stream, anthTools))
	chatRaw = send("/v1/chat/completions", fmt.Sprintf(`{"model":%q,"stream":%t,"messages":[{"role":"user","content":"check status"}]%s}`, model, stream, chatSearch))
	respRaw = send("/v1/responses", fmt.Sprintf(`{"model":%q,"stream":%t,"input":"check status"%s}`, model, stream, respTools))
	return anthRaw, chatRaw, respRaw
}

func assertAnthropicDeferred(t *testing.T, label string, stream bool, raw string, want deferredExpect) {
	t.Helper()
	startU, finalU := extractFinalAnthropicUsage(t, stream, raw)
	if stream && startU != nil {
		if _, dup := startU["magpie_deferred"]; dup {
			t.Fatalf("%s anthropic stream: message_start leaked magpie_deferred: %v", label, startU)
		}
	}
	// Context size invariant (Kelivo 1.3.9): input_tokens and cache_* must equal strictly the last call's context.
	if finalU["input_tokens"] != float64(want.ownInput) ||
		finalU["cache_read_input_tokens"] != float64(want.ownRead) ||
		finalU["cache_creation_input_tokens"] != float64(want.ownWrite) ||
		finalU["output_tokens"] != float64(want.ownOutput) {
		t.Fatalf("%s anthropic stream=%t: told own counts=%v, want in=%d read=%d write=%d out=%d",
			label, stream, finalU, want.ownInput, want.ownRead, want.ownWrite, want.ownOutput)
	}
	rawDef, has := finalU["magpie_deferred"]
	if !want.hasDeferred {
		if has || strings.Contains(raw, `"magpie_deferred"`) {
			t.Fatalf("%s anthropic stream=%t: unexpected magpie_deferred in %s", label, stream, raw)
		}
		return
	}
	if strings.Count(raw, `"magpie_deferred"`) != 1 {
		t.Fatalf("%s anthropic stream=%t: magpie_deferred count=%d, want 1:\n%s", label, stream, strings.Count(raw, `"magpie_deferred"`), raw)
	}
	d, ok := rawDef.(map[string]any)
	if !ok {
		t.Fatalf("%s anthropic stream=%t: missing magpie_deferred in %v", label, stream, finalU)
	}
	if d["input_tokens"] != float64(want.defInput) ||
		d["cache_read_input_tokens"] != float64(want.defRead) ||
		d["cache_creation_input_tokens"] != float64(want.defWrite) ||
		d["output_tokens"] != float64(want.defOutput) {
		t.Fatalf("%s anthropic stream=%t: magpie_deferred=%v, want in=%d read=%d write=%d out=%d",
			label, stream, d, want.defInput, want.defRead, want.defWrite, want.defOutput)
	}
	rawCC, hasCC := d["cache_creation"]
	if want.defWrite1h == 0 {
		if hasCC {
			t.Fatalf("%s anthropic stream=%t: unexpected cache_creation in magpie_deferred when defWrite1h=0: %v", label, stream, rawCC)
		}
	} else {
		cc, ok := rawCC.(map[string]any)
		if !ok ||
			cc["ephemeral_1h_input_tokens"] != float64(want.defWrite1h) ||
			cc["ephemeral_5m_input_tokens"] != float64(want.defWrite-want.defWrite1h) {
			t.Fatalf("%s anthropic stream=%t: magpie_deferred.cache_creation=%v, want 5m=%d 1h=%d (full=%v)",
				label, stream, rawCC, want.defWrite-want.defWrite1h, want.defWrite1h, d)
		}
	}
}

func extractChatFinalUsage(t *testing.T, stream bool, raw string) map[string]any {
	t.Helper()
	if !stream {
		var body struct {
			Usage map[string]any `json:"usage"`
		}
		if err := json.Unmarshal([]byte(raw), &body); err != nil {
			t.Fatalf("unmarshal chat json: %v\n%s", err, raw)
		}
		return body.Usage
	}
	return chatUsageOf(raw)
}

func assertChatDeferred(t *testing.T, label string, stream bool, raw string, want deferredExpect) {
	t.Helper()
	u := extractChatFinalUsage(t, stream, raw)
	wantOwnPrompt := want.ownInput + want.ownRead + want.ownWrite
	details, _ := u["prompt_tokens_details"].(map[string]any)
	if u["prompt_tokens"] != float64(wantOwnPrompt) ||
		u["completion_tokens"] != float64(want.ownOutput) ||
		details["cached_tokens"] != float64(want.ownRead) ||
		details["cache_write_tokens"] != float64(want.ownWrite) {
		t.Fatalf("%s chat stream=%t: told own counts=%v, want prompt=%d read=%d write=%d out=%d",
			label, stream, u, wantOwnPrompt, want.ownRead, want.ownWrite, want.ownOutput)
	}
	rawDef, has := u["magpie_deferred"]
	if !want.hasDeferred {
		if has || strings.Contains(raw, `"magpie_deferred"`) {
			t.Fatalf("%s chat stream=%t: unexpected magpie_deferred in %s", label, stream, raw)
		}
		return
	}
	if strings.Count(raw, `"magpie_deferred"`) != 1 {
		t.Fatalf("%s chat stream=%t: magpie_deferred count=%d, want 1:\n%s", label, stream, strings.Count(raw, `"magpie_deferred"`), raw)
	}
	d, ok := rawDef.(map[string]any)
	if !ok {
		t.Fatalf("%s chat stream=%t: missing magpie_deferred in %v", label, stream, u)
	}
	wantDefPrompt := want.defInput + want.defRead + want.defWrite
	if d["prompt_tokens"] != float64(wantDefPrompt) ||
		d["completion_tokens"] != float64(want.defOutput) ||
		d["cached_tokens"] != float64(want.defRead) ||
		d["cache_write_tokens"] != float64(want.defWrite) {
		t.Fatalf("%s chat stream=%t: magpie_deferred=%v, want prompt=%d read=%d write=%d out=%d",
			label, stream, d, wantDefPrompt, want.defRead, want.defWrite, want.defOutput)
	}
}

func assertResponsesDeferred(t *testing.T, label string, stream bool, raw string, want deferredExpect) {
	t.Helper()
	resObj, events := parseResponsesFinalAndEvents(t, stream, raw)
	for _, ev := range events {
		if ev["type"] != "response.completed" {
			b, _ := json.Marshal(ev)
			if strings.Contains(string(b), "magpie_deferred") {
				t.Fatalf("%s responses stream: non-terminal event %v leaked magpie_deferred", label, ev["type"])
			}
		}
	}
	u, _ := resObj["usage"].(map[string]any)
	wantOwnPrompt := want.ownInput + want.ownRead + want.ownWrite
	details, _ := u["input_tokens_details"].(map[string]any)
	if u["input_tokens"] != float64(wantOwnPrompt) ||
		u["output_tokens"] != float64(want.ownOutput) ||
		details["cached_tokens"] != float64(want.ownRead) ||
		details["cache_write_tokens"] != float64(want.ownWrite) {
		t.Fatalf("%s responses stream=%t: told own counts=%v, want input=%d read=%d write=%d out=%d",
			label, stream, u, wantOwnPrompt, want.ownRead, want.ownWrite, want.ownOutput)
	}
	rawDef, has := u["magpie_deferred"]
	if !want.hasDeferred {
		if has || strings.Contains(raw, `"magpie_deferred"`) {
			t.Fatalf("%s responses stream=%t: unexpected magpie_deferred in %s", label, stream, raw)
		}
		return
	}
	if strings.Count(raw, `"magpie_deferred"`) != 1 {
		t.Fatalf("%s responses stream=%t: magpie_deferred count=%d, want 1:\n%s", label, stream, strings.Count(raw, `"magpie_deferred"`), raw)
	}
	d, ok := rawDef.(map[string]any)
	if !ok {
		t.Fatalf("%s responses stream=%t: missing magpie_deferred in %v", label, stream, u)
	}
	wantDefPrompt := want.defInput + want.defRead + want.defWrite
	if d["input_tokens"] != float64(wantDefPrompt) ||
		d["output_tokens"] != float64(want.defOutput) ||
		d["cached_tokens"] != float64(want.defRead) ||
		d["cache_write_tokens"] != float64(want.defWrite) {
		t.Fatalf("%s responses stream=%t: magpie_deferred=%v, want input=%d read=%d write=%d out=%d",
			label, stream, d, wantDefPrompt, want.defRead, want.defWrite, want.defOutput)
	}
}

func assertLedgerMatches(t *testing.T, label string, r usage.Record, want deferredExpect) {
	t.Helper()
	if r.Input != want.ownInput+want.defInput ||
		r.CacheRead != want.ownRead+want.defRead ||
		r.CacheWrite != want.ownWrite+want.defWrite ||
		r.CacheWrite1h != want.ownWrite1h+want.defWrite1h ||
		r.Output != want.ownOutput+want.defOutput {
		t.Fatalf("%s ledger=%+v, want in=%d read=%d write=%d write1h=%d out=%d",
			label, r, want.ownInput+want.defInput, want.ownRead+want.defRead, want.ownWrite+want.defWrite, want.ownWrite1h+want.defWrite1h, want.ownOutput+want.defOutput)
	}
}

func lastModelUsage(t *testing.T) usage.Record {
	t.Helper()
	rows := usage.Load(time.Time{})
	for i := len(rows) - 1; i >= 0; i-- {
		if rows[i].Source != usage.SourceSearch {
			return rows[i]
		}
	}
	t.Fatal("no model usage record found")
	return usage.Record{}
}

// Source 1: Claude subscription bridge multi-message turn vs single-message
// turn across all 3 inbound formats (Anthropic, Chat, Responses), streamed and
// whole (#9584).
func TestDeferredToldFromClaudeSubscriptionAllFormats(t *testing.T) {
	if su := startUsage(Usage{Input: 14, CacheRead: 150, Deferred: &Usage{Input: 10, CacheRead: 100}}, nil); su.Deferred != nil {
		t.Fatalf("startUsage leaked Deferred into message_start: %+v", su)
	}
	script := `#!/bin/sh
if [ "$1" = auth ]; then echo '{"loggedIn":true,"authMethod":"claude.ai","apiProvider":"firstParty","email":"def@example.com","subscriptionType":"max"}'; exit 0; fi
while read -r line; do
  mode=$(cat "$TEST_DEF_MODE_FILE")
  case "$mode" in
    multi)
      echo '{"type":"stream_event","event":{"type":"message_start","message":{"id":"m1","model":"claude-sonnet-5","usage":{"input_tokens":10,"cache_read_input_tokens":100,"cache_creation_input_tokens":20}}}}'
      echo '{"type":"stream_event","event":{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"toolu_ts1","name":"ToolSearch"}}}'
      echo '{"type":"stream_event","event":{"type":"content_block_stop","index":0}}'
      echo '{"type":"stream_event","event":{"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"input_tokens":10,"cache_read_input_tokens":100,"cache_creation_input_tokens":20,"output_tokens":12}}}'
      echo '{"type":"stream_event","event":{"type":"message_stop"}}'
      echo '{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_ts1","content":"loaded"}]}}'
      echo '{"type":"stream_event","event":{"type":"message_start","message":{"id":"m2","model":"claude-sonnet-5","usage":{"input_tokens":14,"cache_read_input_tokens":150,"cache_creation_input_tokens":5}}}}'
      echo '{"type":"stream_event","event":{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}}'
      echo '{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"All set."}}}'
      echo '{"type":"stream_event","event":{"type":"content_block_stop","index":0}}'
      echo '{"type":"stream_event","event":{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"input_tokens":14,"cache_read_input_tokens":150,"cache_creation_input_tokens":5,"output_tokens":20}}}'
      echo '{"type":"stream_event","event":{"type":"message_stop"}}'
      echo '{"type":"result","subtype":"success","is_error":false,"result":""}'
      ;;
    multi_1h)
      echo '{"type":"stream_event","event":{"type":"message_start","message":{"id":"m1h_1","model":"claude-sonnet-5","usage":{"input_tokens":10,"cache_read_input_tokens":100,"cache_creation_input_tokens":50,"cache_creation":{"ephemeral_5m_input_tokens":20,"ephemeral_1h_input_tokens":30}}}}}'
      echo '{"type":"stream_event","event":{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"toolu_ts1h","name":"ToolSearch"}}}'
      echo '{"type":"stream_event","event":{"type":"content_block_stop","index":0}}'
      echo '{"type":"stream_event","event":{"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"input_tokens":10,"cache_read_input_tokens":100,"cache_creation_input_tokens":50,"cache_creation":{"ephemeral_5m_input_tokens":20,"ephemeral_1h_input_tokens":30},"output_tokens":12}}}'
      echo '{"type":"stream_event","event":{"type":"message_stop"}}'
      echo '{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_ts1h","content":"loaded"}]}}'
      echo '{"type":"stream_event","event":{"type":"message_start","message":{"id":"m1h_2","model":"claude-sonnet-5","usage":{"input_tokens":14,"cache_read_input_tokens":150,"cache_creation_input_tokens":5,"cache_creation":{"ephemeral_5m_input_tokens":5,"ephemeral_1h_input_tokens":0}}}}}'
      echo '{"type":"stream_event","event":{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}}'
      echo '{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"All set 1h."}}}'
      echo '{"type":"stream_event","event":{"type":"content_block_stop","index":0}}'
      echo '{"type":"stream_event","event":{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"input_tokens":14,"cache_read_input_tokens":150,"cache_creation_input_tokens":5,"cache_creation":{"ephemeral_5m_input_tokens":5,"ephemeral_1h_input_tokens":0},"output_tokens":20}}}'
      echo '{"type":"stream_event","event":{"type":"message_stop"}}'
      echo '{"type":"result","subtype":"success","is_error":false,"result":""}'
      ;;
    single)
      echo '{"type":"stream_event","event":{"type":"message_start","message":{"id":"m1","model":"claude-sonnet-5","usage":{"input_tokens":14,"cache_read_input_tokens":150,"cache_creation_input_tokens":5}}}}'
      echo '{"type":"stream_event","event":{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}}'
      echo '{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Direct."}}}'
      echo '{"type":"stream_event","event":{"type":"content_block_stop","index":0}}'
      echo '{"type":"stream_event","event":{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"input_tokens":14,"cache_read_input_tokens":150,"cache_creation_input_tokens":5,"output_tokens":20}}}'
      echo '{"type":"stream_event","event":{"type":"message_stop"}}'
      echo '{"type":"result","subtype":"success","is_error":false,"result":""}'
      ;;
  esac
done
`
	_, srv, dir := startFakeClaudeBridge(t, script)
	modeFile := filepath.Join(dir, "def_mode.txt")
	t.Setenv("TEST_DEF_MODE_FILE", modeFile)
	h := srv.Config.Handler

	for _, tc := range []struct {
		mode string
		want deferredExpect
	}{
		{"multi", deferredExpect{ownInput: 14, ownRead: 150, ownWrite: 5, ownOutput: 32, defInput: 10, defRead: 100, defWrite: 20, defOutput: 0, hasDeferred: true}},
		{"multi_1h", deferredExpect{ownInput: 14, ownRead: 150, ownWrite: 5, ownWrite1h: 0, ownOutput: 32, defInput: 10, defRead: 100, defWrite: 50, defWrite1h: 30, defOutput: 0, hasDeferred: true}},
		{"single", deferredExpect{ownInput: 14, ownRead: 150, ownWrite: 5, ownOutput: 20, hasDeferred: false}},
	} {
		if err := os.WriteFile(modeFile, []byte(tc.mode), 0o600); err != nil {
			t.Fatal(err)
		}
		for _, stream := range []bool{false, true} {
			send := func(path, body string) string {
				rec := httptest.NewRecorder()
				req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("x-api-key", Token)
				req.RemoteAddr = "127.0.0.1:12345"
				h.ServeHTTP(rec, req)
				if rec.Code != http.StatusOK {
					t.Fatalf("%s: %d %s", path, rec.Code, rec.Body.String())
				}
				return rec.Body.String()
			}
			label := "claude-bridge/" + tc.mode
			prompt := fmt.Sprintf("ask %s %t", tc.mode, stream)
			anthRaw := send("/v1/messages", fmt.Sprintf(`{"model":"claude/claude-sonnet-5","max_tokens":128,"stream":%t,"messages":[{"role":"user","content":%q}]}`, stream, prompt+" anth"))
			assertAnthropicDeferred(t, label, stream, anthRaw, tc.want)
			assertLedgerMatches(t, label+"/anthropic", lastModelUsage(t), tc.want)

			chatRaw := send("/v1/chat/completions", fmt.Sprintf(`{"model":"claude/claude-sonnet-5","stream":%t,"messages":[{"role":"user","content":%q}]}`, stream, prompt+" chat"))
			assertChatDeferred(t, label, stream, chatRaw, tc.want)
			assertLedgerMatches(t, label+"/chat", lastModelUsage(t), tc.want)

			respRaw := send("/v1/responses", fmt.Sprintf(`{"model":"claude/claude-sonnet-5","stream":%t,"input":%q}`, stream, prompt+" resp"))
			assertResponsesDeferred(t, label, stream, respRaw, tc.want)
			assertLedgerMatches(t, label+"/responses", lastModelUsage(t), tc.want)
		}
	}

	// Lossless round-trip of Anthropic magpie_deferred 1h cache writes through aUsage.
	u1h := Usage{Input: 14, CacheRead: 150, CacheWrite: 5, Output: 32,
		Deferred: &Usage{Input: 10, CacheRead: 100, CacheWrite: 50, CacheWrite1h: 30}}
	ab, err := json.Marshal(u1h.anthropic())
	if err != nil {
		t.Fatal(err)
	}
	var au aUsage
	if err := json.Unmarshal(ab, &au); err != nil {
		t.Fatal(err)
	}
	gotA := au.usage()
	if gotA.Deferred == nil || *gotA.Deferred != *u1h.Deferred {
		t.Fatalf("aUsage round-trip Deferred = %+v, want %+v", gotA.Deferred, u1h.Deferred)
	}
}

// Source 2: agy-cli Anthropic plugin reporting magpie_deferred (passthrough on
// Anthropic without duplicating magpie_deferred, and translated on Anthropic,
// Chat and Responses), streamed and whole, plus omitted when absent (#9584).
func TestDeferredToldFromAgyPluginAllFormats(t *testing.T) {
	bun := testenv.Bun(t)
	fresh(t)
	t.Setenv("MAGPIE_BUN", bun)
	t.Setenv("FAKE_ID", "agy-cli")
	t.Setenv("FAKE_AGY", "1")
	t.Cleanup(plugin.Settle)

	var withDef atomic.Bool
	testenv.FakeVendor(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var q struct {
			Stream bool `json:"stream"`
		}
		_ = json.Unmarshal(b, &q)
		defField := ""
		if withDef.Load() {
			defField = `,"magpie_deferred":{"input_tokens":9412,"cache_read_input_tokens":500,"cache_creation_input_tokens":30,"output_tokens":90}`
		}
		usageJSON := `{"input_tokens":3133,"cache_read_input_tokens":7177,"cache_creation_input_tokens":40,"output_tokens":331` + defField + `}`
		if q.Stream {
			w.Header().Set("Content-Type", "text/event-stream")
			io.WriteString(w, sse(
				"event: message_start\n"+`data: {"type":"message_start","message":{"id":"msg_agy","type":"message","role":"assistant","model":"fake-hydrogen","content":[],"stop_reason":null,"stop_sequence":null,"usage":{"input_tokens":3133,"cache_read_input_tokens":7177,"cache_creation_input_tokens":40,"output_tokens":0}}}`,
				"event: content_block_start\n"+`data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
				"event: content_block_delta\n"+`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Fetched answer."}}`,
				"event: content_block_stop\n"+`data: {"type":"content_block_stop","index":0}`,
				"event: message_delta\n"+`data: {"type":"message_delta","delta":{"stop_reason":"end_turn","stop_sequence":null},"usage":`+usageJSON+`}`,
				"event: message_stop\n"+`data: {"type":"message_stop"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"id":"msg_agy","type":"message","role":"assistant","model":"fake-hydrogen","content":[{"type":"text","text":"Fetched answer."}],"stop_reason":"end_turn","stop_sequence":null,"usage":`+usageJSON+`}`)
	}))
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	abs, _ := filepath.Abs("../plugin/testdata/fake/index.js")
	if _, err := plugin.Add(ctx, abs); err != nil {
		t.Fatal(err)
	}
	if _, err := plugin.Providers(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := plugin.APIKey(ctx, "agy-cli", 0, nil, "k1", plugin.NewAccount); err != nil {
		t.Fatal(err)
	}
	model := provider.PluginID("agy-cli") + "/fake-hydrogen"
	h := New().Handler()

	for _, has := range []bool{true, false} {
		withDef.Store(has)
		want := deferredExpect{ownInput: 3133, ownRead: 7177, ownWrite: 40, ownOutput: 331, hasDeferred: has}
		if has {
			want.defInput, want.defRead, want.defWrite, want.defOutput = 9412, 500, 30, 90
		}
		for _, stream := range []bool{false, true} {
			label := fmt.Sprintf("agy-plugin/def=%t", has)
			anthRaw, chatRaw, respRaw := callAllThreeProtocols(t, h, model, stream, false)
			assertAnthropicDeferred(t, label, stream, anthRaw, want)
			assertChatDeferred(t, label, stream, chatRaw, want)
			assertResponsesDeferred(t, label, stream, respRaw, want)
			assertLedgerMatches(t, label, lastModelUsage(t), want)
		}
	}
}

// Source 3: magpie's own searchRounds across all 3 inbound formats (Anthropic,
// Chat, Responses), streamed and whole, plus omitted when no search round ran
// (#9584). Also checks rUsage lossless round-trip of magpie_deferred.
func TestDeferredToldFromSearchRoundsAllFormats(t *testing.T) {
	fresh(t)
	apis := newSearchAPIs(t)
	if err := provider.SetSearchAPI(apis.api("tavily", "tvly-k")); err != nil {
		t.Fatal(err)
	}

	var doSearch atomic.Bool
	var round atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var q struct {
			Stream bool `json:"stream"`
		}
		_ = json.Unmarshal(b, &q)
		if doSearch.Load() && round.Add(1)%2 == 1 {
			if !q.Stream {
				w.Header().Set("Content-Type", "application/json")
				io.WriteString(w, `{"id":"m1","type":"message","role":"assistant","model":"m","content":[{"type":"tool_use","id":"call_ws","name":"web_search","input":{"query":"latest go"}}],"stop_reason":"tool_use","usage":{"input_tokens":8,"cache_read_input_tokens":200,"cache_creation_input_tokens":15,"output_tokens":9}}`)
				return
			}
			writeStream(w, []string{
				`{"type":"message_start","message":{"id":"m1","type":"message","role":"assistant","model":"m","content":[],"usage":{"input_tokens":8,"cache_read_input_tokens":200,"cache_creation_input_tokens":15,"output_tokens":0}}}`,
				`{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"call_ws","name":"web_search","input":{}}}`,
				`{"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{\"query\":\"latest go\"}"}}`,
				`{"type":"content_block_stop","index":0}`,
				`{"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":9}}`,
				`{"type":"message_stop"}`,
			}, false, "")
			return
		}
		if !q.Stream {
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"id":"m2","type":"message","role":"assistant","model":"m","content":[{"type":"text","text":"Go 1.27.1 is out."}],"stop_reason":"end_turn","usage":{"input_tokens":12,"cache_read_input_tokens":240,"cache_creation_input_tokens":6,"output_tokens":16}}`)
			return
		}
		writeStream(w, []string{
			`{"type":"message_start","message":{"id":"m2","type":"message","role":"assistant","model":"m","content":[],"usage":{"input_tokens":12,"cache_read_input_tokens":240,"cache_creation_input_tokens":6,"output_tokens":0}}}`,
			anthText("Go 1.27.1 is out."),
			anthStop(16),
			`{"type":"message_stop"}`,
		}, false, "")
	}))
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "up", Name: "UP", Key: "k", Models: []string{"m"}, Anthropic: up.URL}); err != nil {
		t.Fatal(err)
	}
	h := lanGuard(New().Handler())

	for _, has := range []bool{true, false} {
		doSearch.Store(has)
		round.Store(0)
		want := deferredExpect{ownInput: 12, ownRead: 240, ownWrite: 6, ownOutput: 16, hasDeferred: has}
		if has {
			want.ownOutput = 25
			want.defInput, want.defRead, want.defWrite, want.defOutput = 8, 200, 15, 0
		}
		for _, stream := range []bool{false, true} {
			round.Store(0)
			label := fmt.Sprintf("search-rounds/def=%t", has)
			anthRaw, chatRaw, respRaw := callAllThreeProtocols(t, h, "up/m", stream, true)
			assertAnthropicDeferred(t, label, stream, anthRaw, want)
			assertChatDeferred(t, label, stream, chatRaw, want)
			assertResponsesDeferred(t, label, stream, respRaw, want)
			assertLedgerMatches(t, label, lastModelUsage(t), want)
		}
	}

	// Lossless round-trip of Responses magpie_deferred through rUsage.
	u := Usage{Input: 12, CacheRead: 240, CacheWrite: 6, Output: 25, Deferred: &Usage{Input: 8, CacheRead: 200, CacheWrite: 15, Output: 4}}
	rb, err := json.Marshal(u.responses())
	if err != nil {
		t.Fatal(err)
	}
	var ru rUsage
	if err := json.Unmarshal(rb, &ru); err != nil {
		t.Fatal(err)
	}
	got := ru.usage()
	if got.Deferred == nil || *got.Deferred != *u.Deferred {
		t.Fatalf("rUsage round-trip Deferred = %+v, want %+v", got.Deferred, u.Deferred)
	}
}
