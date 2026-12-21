package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/provider"
)

// #10995: ZCode 4.2's bundled deepseek-flash rule on anthropic-messages emits
// {"thinking":{"type":"enabled"},"output_config":{"effort":"low"}} without
// thinking.budget_tokens, which strict Messages upstreams (e.g. PackyCode)
// reject with HTTP 400 "***.enabled.budget_tokens: Field required".
func TestWithThinkingBudget(t *testing.T) {
	for _, c := range []struct {
		name       string
		body       string
		wantBudget int64
		wantType   string
	}{
		{
			name:       "low effort fills 4096",
			body:       `{"model":"deepseek-flash-fast","max_tokens":32768,"thinking":{"type":"enabled"},"output_config":{"effort":"low"}}`,
			wantBudget: 4096, wantType: "enabled",
		},
		{
			name:       "high effort fills 24000",
			body:       `{"model":"deepseek-flash-fast","max_tokens":32768,"thinking":{"type":"enabled"},"output_config":{"effort":"high"}}`,
			wantBudget: 24000, wantType: "enabled",
		},
		{
			name:       "max effort fills 32000 under 32768",
			body:       `{"model":"deepseek-flash-fast","max_tokens":32768,"thinking":{"type":"enabled"},"output_config":{"effort":"max"}}`,
			wantBudget: 32000, wantType: "enabled",
		},
		{
			name:       "unset effort fills default 10000",
			body:       `{"model":"deepseek-flash-fast","max_tokens":32768,"thinking":{"type":"enabled"}}`,
			wantBudget: 10000, wantType: "enabled",
		},
		{
			name:       "clamped below max_tokens leaving 1024 for output",
			body:       `{"model":"deepseek-flash-fast","max_tokens":16384,"thinking":{"type":"enabled"},"output_config":{"effort":"high"}}`,
			wantBudget: 15360, wantType: "enabled",
		},
		{
			name:       "small max_tokens above 1024 clamped to max_tokens-1",
			body:       `{"model":"deepseek-flash-fast","max_tokens":1500,"thinking":{"type":"enabled"},"output_config":{"effort":"low"}}`,
			wantBudget: 1499, wantType: "enabled",
		},
		{
			name:       "max_tokens <= 1024 left untouched",
			body:       `{"model":"deepseek-flash-fast","max_tokens":1024,"thinking":{"type":"enabled"},"output_config":{"effort":"low"}}`,
			wantBudget: 0, wantType: "enabled",
		},
		{
			name:       "explicit positive budget_tokens preserved",
			body:       `{"model":"deepseek-flash-fast","max_tokens":32768,"thinking":{"type":"enabled","budget_tokens":8192},"output_config":{"effort":"max"}}`,
			wantBudget: 8192, wantType: "enabled",
		},
		{
			name:       "disabled thinking untouched",
			body:       `{"model":"deepseek-flash-fast","max_tokens":32768,"thinking":{"type":"disabled"}}`,
			wantBudget: 0, wantType: "disabled",
		},
		{
			name:       "adaptive thinking untouched",
			body:       `{"model":"claude-opus-5-5","max_tokens":32768,"thinking":{"type":"adaptive"}}`,
			wantBudget: 0, wantType: "adaptive",
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			out := withThinkingBudget([]byte(c.body))
			if got := gjson.GetBytes(out, "thinking.type").String(); got != c.wantType {
				t.Errorf("thinking.type = %q, want %q: %s", got, c.wantType, out)
			}
			if got := gjson.GetBytes(out, "thinking.budget_tokens").Int(); got != c.wantBudget {
				t.Errorf("thinking.budget_tokens = %d, want %d: %s", got, c.wantBudget, out)
			}
		})
	}
}

// #10995 end-to-end: a relayed Anthropic /v1/messages request with
// thinking.type=enabled and no budget_tokens reaches a strict Messages upstream
// with budget_tokens filled (and < max_tokens), while adaptive-only Claudes
// still become adaptive without budget_tokens.
func TestPassthroughAnthropicEnabledThinkingFillsMissingBudget(t *testing.T) {
	fresh(t)
	var mu sync.Mutex
	var gotBodies [][]byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		gotBodies = append(gotBodies, b)
		mu.Unlock()
		th := gjson.GetBytes(b, "thinking")
		if th.Get("type").String() == "enabled" && th.Get("budget_tokens").Int() <= 0 {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(400)
			io.WriteString(w, `{"type":"error","error":{"type":"invalid_request_error","message":"thinking.enabled.budget_tokens: Field required"}}`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"id": "msg_1", "type": "message", "role": "assistant", "model": gjson.GetBytes(b, "model").String(),
			"content":     []map[string]any{{"type": "text", "text": "ok"}},
			"stop_reason": "end_turn",
			"usage":       map[string]any{"input_tokens": 10, "output_tokens": 2},
		})
	}))
	t.Cleanup(srv.Close)
	if err := provider.Save(provider.Provider{
		ID: "packycode", Name: "PackyCode", Key: "k", Anthropic: srv.URL,
		Models: []string{"deepseek-flash-fast", "claude-opus-5-5"},
	}); err != nil {
		t.Fatal(err)
	}
	h := New().Handler()
	for _, tc := range []struct {
		model, effort string
		wantType      string
		wantBudget    int64
	}{
		{"packycode/deepseek-flash-fast", "low", "enabled", 4096},
		{"packycode/deepseek-flash-fast", "max", "enabled", 32000},
		{"packycode/claude-opus-5-5", "high", "adaptive", 0},
	} {
		body := `{"model":"` + tc.model + `","max_tokens":32768,"thinking":{"type":"enabled"},"output_config":{"effort":"` + tc.effort + `"},"messages":[{"role":"user","content":"hi"}]}`
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/messages", strings.NewReader(body)))
		if rec.Code != 200 {
			t.Fatalf("%s (%s): status %d: %s", tc.model, tc.effort, rec.Code, rec.Body.String())
		}
		mu.Lock()
		sent := gotBodies[len(gotBodies)-1]
		mu.Unlock()
		if got := gjson.GetBytes(sent, "thinking.type").String(); got != tc.wantType {
			t.Errorf("%s (%s): sent thinking.type = %q, want %q: %s", tc.model, tc.effort, got, tc.wantType, sent)
		}
		if got := gjson.GetBytes(sent, "thinking.budget_tokens").Int(); got != tc.wantBudget {
			t.Errorf("%s (%s): sent budget_tokens = %d, want %d: %s", tc.model, tc.effort, got, tc.wantBudget, sent)
		}
	}
}
