package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// #9522, #10288: DSH routes omit per-model maxTokens and raise
// defaultMaxTokens to the largest omitted model on the route so DSH reserves
// nothing before compacting. The gateway caps each DSH / ds-bot request to the
// model's own published limit (or DshDefaultOutput when unknown) while letting
// large-output models reach their full limit, keeping smaller client asks,
// honoring user Max output, and leaving non-DSH clients unchanged.
func TestDshOutputCappedPerModel(t *testing.T) {
	fresh(t)
	// package agent registers DSH's User-Agent via usage.Agents and isn't linked here.
	wasAgents := usage.PluginAgents
	usage.PluginAgents = func() []usage.Known {
		return []usage.Known{{ID: "dsh", Names: []string{"dsh", "deepseek-harness"}, UA: []string{"deepseek-harness"}}}
	}
	t.Cleanup(func() { usage.PluginAgents = wasAgents })
	var mu sync.Mutex
	var last map[string]any
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		mu.Lock()
		last = m
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/messages"):
			io.WriteString(w, `{"id":"m1","type":"message","role":"assistant","content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn","usage":{"input_tokens":1,"output_tokens":1}}`)
		case strings.HasSuffix(r.URL.Path, "/responses"):
			io.WriteString(w, `{"id":"r1","status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"ok"}]}],"usage":{"input_tokens":1,"output_tokens":1}}`)
		case strings.Contains(strings.ToLower(r.URL.Path), "generatecontent"):
			line := `{"candidates":[{"content":{"role":"model","parts":[{"text":"ok"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":1,"candidatesTokenCount":1}}`
			if strings.Contains(r.URL.Path, "streamGenerateContent") {
				w.Header().Set("Content-Type", "text/event-stream")
				io.WriteString(w, "data: "+line+"\n\n")
			} else {
				io.WriteString(w, line)
			}
		default:
			io.WriteString(w, `{"id":"c1","choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1}}`)
		}
	}))
	t.Cleanup(up.Close)

	p := provider.Provider{
		ID:        "mix",
		Name:      "Mix",
		Key:       "k",
		Chat:      up.URL + "/v1",
		Responses: up.URL + "/v1",
		Anthropic: up.URL,
		Gemini:    up.URL + "/v1beta",
		Models:    []string{"big", "mid", "tight", "overwin", "unknown", "usercap", "userunknown"},
	}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive("mix", p.Chat, []catalog.Model{
		{ID: "big", Name: "big", Context: 1000000, Output: 384000},
		{ID: "mid", Name: "mid", Context: 1048576, Output: 65536},
		{ID: "tight", Name: "tight", Context: 100000, Output: 32000},
		{ID: "overwin", Name: "overwin", Context: 128000, Output: 384000},
		{ID: "unknown", Name: "unknown", Context: 200000},
		{ID: "usercap", Name: "usercap", Context: 1000000, Output: 384000},
		{ID: "userunknown", Name: "userunknown", Context: 200000},
	}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetModelOutput("mix/usercap", 64000); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetModelOutput("mix/userunknown", 128000); err != nil {
		t.Fatal(err)
	}
	// Gemini-only provider so the Gemini request forwards natively without Chat translation.
	gmix := provider.Provider{
		ID:     "gmix",
		Name:   "GMix",
		Key:    "k",
		Gemini: up.URL + "/v1beta",
		Models: []string{"mid"},
	}
	if err := provider.Save(gmix); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive("gmix", gmix.Gemini, []catalog.Model{
		{ID: "mid", Name: "mid", Context: 1048576, Output: 65536},
	}); err != nil {
		t.Fatal(err)
	}
	h := New().Handler()
	sendTok := func(path, tok, ua, body string) map[string]any {
		t.Helper()
		mu.Lock()
		last = nil
		mu.Unlock()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+tok)
		req.Header.Set("User-Agent", ua)
		h.ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatalf("%s (%s): %d %s", path, ua, rec.Code, rec.Body.String())
		}
		mu.Lock()
		defer mu.Unlock()
		return last
	}
	send := func(path, ua, body string) map[string]any {
		t.Helper()
		return sendTok(path, "magpie", ua, body)
	}
	num := func(m map[string]any, keys ...string) int {
		cur := any(m)
		for _, k := range keys {
			obj, _ := cur.(map[string]any)
			cur = obj[k]
		}
		f, _ := cur.(float64)
		return int(f)
	}

	// Chat: big keeps full 384000; mid/tight/overwin/unknown are capped; lower ask kept; user outputs honored.
	chatCases := []struct {
		name, ua, model string
		ask, want       int
	}{
		{"dsh big keeps 384k", dshUA, "big", 384000, 384000},
		{"dsh mid capped from 384k", dshUA, "mid", 384000, 65536},
		{"dsh tight capped to 32k", dshUA, "tight", 95000, 32000},
		{"dsh overwin capped to window", dshUA, "overwin", 384000, 128000},
		{"dsh unknown capped to DshDefaultOutput", dshUA, "unknown", 384000, DshDefaultOutput},
		{"dsh lower ask kept", dshUA, "big", 16000, 16000},
		{"dsh usercap honored", dshUA, "usercap", 384000, 64000},
		{"dsh userunknown honored", dshUA, "userunknown", 384000, 128000},
		{"non-dsh mid untouched", "claude-cli/2.0", "mid", 128000, 128000},
		{"non-dsh unknown untouched", "other-client/1.0", "unknown", 128000, 128000},
	}
	for _, tc := range chatCases {
		t.Run(tc.name, func(t *testing.T) {
			got := send("/v1/chat/completions", tc.ua, `{"model":"mix/`+tc.model+`","max_completion_tokens":`+strconv.Itoa(tc.ask)+`,"messages":[{"role":"user","content":"hi"}]}`)
			if n := num(got, "max_completion_tokens"); n != tc.want {
				t.Errorf("got max_completion_tokens=%d, want %d (body=%v)", n, tc.want, got)
			}
		})
	}

	// Responses: max_output_tokens capped.
	resp := send("/v1/responses", dshUA, `{"model":"mix/mid","max_output_tokens":384000,"input":"hi"}`)
	if n := num(resp, "max_output_tokens"); n != 65536 {
		t.Errorf("responses: got max_output_tokens=%d, want 65536", n)
	}

	// Anthropic: max_tokens and thinking.budget_tokens capped together.
	anth := send("/v1/messages", dshUA, `{"model":"mix/mid","max_tokens":384000,"thinking":{"type":"enabled","budget_tokens":80000},"messages":[{"role":"user","content":"hi"}]}`)
	if n := num(anth, "max_tokens"); n != 65536 {
		t.Errorf("anthropic: got max_tokens=%d, want 65536", n)
	}
	if b := num(anth, "thinking", "budget_tokens"); b != 65535 {
		t.Errorf("anthropic: got budget_tokens=%d, want 65535", b)
	}

	// Token-identified dsh and ds-bot callers are capped even with a generic SDK UA.
	for _, id := range []string{"dsh", "ds-bot"} {
		got := sendTok("/v1/chat/completions", TokenFor(id), "openai-node/4.0", `{"model":"mix/mid","max_completion_tokens":384000,"messages":[{"role":"user","content":"hi"}]}`)
		if n := num(got, "max_completion_tokens"); n != 65536 {
			t.Errorf("token %s: got max_completion_tokens=%d, want 65536", id, n)
		}
	}

	// Gemini: generationConfig.maxOutputTokens capped (including google-genai-sdk composite UA),
	// both when forwarded natively to Gemini and when translated to Chat.
	gemUA := "google-genai-sdk/2.32.0 gl-node/v25.8.2, deepseek-harness/0.3.0-rc.3 dsh-profile/headless"
	gem := send("/v1beta/models/gmix/mid:generateContent", gemUA, `{"contents":[{"role":"user","parts":[{"text":"hi"}]}],"generationConfig":{"maxOutputTokens":384000}}`)
	if n := num(gem, "generationConfig", "maxOutputTokens"); n != 65536 {
		t.Errorf("gemini native: got maxOutputTokens=%d, want 65536 (body=%v)", n, gem)
	}
	gemChat := send("/v1beta/models/mix/mid:generateContent", gemUA, `{"contents":[{"role":"user","parts":[{"text":"hi"}]}],"generationConfig":{"maxOutputTokens":384000}}`)
	if n := num(gemChat, "max_tokens"); n != 65536 {
		t.Errorf("gemini->chat: got max_tokens=%d, want 65536 (body=%v)", n, gemChat)
	}
}
