package gateway

import (
	"net/http/httptest"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// #9203: Bailian's Token Plan serves OpenAI Responses at /compatible-mode/v1
// (Codex guide sets wire_api = "responses"), so /v1/responses requests relay
// there directly while /v1/chat/completions continues to relay to Chat.
func TestBailianTokenPlanRelaysResponses(t *testing.T) {
	fresh(t)
	const wantBase = "https://token-plan.cn-beijing.maas.aliyuncs.com/compatible-mode/v1"
	p, err := provider.FromPreset("bailian-token-plan")
	if err != nil {
		t.Fatal(err)
	}
	if p.Responses != wantBase {
		t.Fatalf("preset responses %q, want %q", p.Responses, wantBase)
	}
	f := &fake{t: t, ctype: "application/json", reply: `{"id":"r1","object":"response","status":"completed","output":[]}`}
	up := httptest.NewServer(f)
	t.Cleanup(up.Close)
	p.Key, p.Models = "sk-sp-test", []string{"qwen4-max"}
	p.Chat, p.Responses = up.URL+"/compatible-mode/v1", up.URL+"/compatible-mode/v1"
	p.Anthropic = ""
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	code, body := post(t, "/v1/responses", `{"model":"bailian-token-plan/qwen4-max","stream":false,"input":"hi"}`)
	if code != 200 {
		t.Fatalf("responses: %d %s", code, body)
	}
	if f.path != "/compatible-mode/v1/responses" {
		t.Errorf("responses asked at %q, want /compatible-mode/v1/responses", f.path)
	}
	// DashScope upgrades non-streaming Chat requests to streaming upstream.
	f.ctype, f.reply = "text/event-stream", chatSSEReply("hi")
	code, body = post(t, "/v1/chat/completions", `{"model":"bailian-token-plan/qwen4-max","stream":false,"messages":[{"role":"user","content":"hi"}]}`)
	if code != 200 {
		t.Fatalf("chat: %d %s", code, body)
	}
	if f.path != "/compatible-mode/v1/chat/completions" {
		t.Errorf("chat asked at %q, want /compatible-mode/v1/chat/completions", f.path)
	}
}
