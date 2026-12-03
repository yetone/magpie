package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
)

// ai& is a preset (jwu323 on X): OpenAI's chat completions at
// api.aiand.com/v1 and Anthropic's Messages at api.aiand.com, the key as
// Bearer, models.dev's aiand entry, pay as you go, and an entry imported
// at either address, or OpenCode's aiand key, is the preset.
func TestAiandPreset(t *testing.T) {
	p, err := FromPreset("aiand")
	if err != nil {
		t.Fatal(err)
	}
	if p.Name != "ai&" || p.Icon != "aiand" || p.Catalog != "aiand" ||
		p.Website != "https://docs.aiand.com" || p.KeysURL != "https://console.aiand.com" {
		t.Fatalf("preset: %+v", p)
	}
	if p.Chat != "https://api.aiand.com/v1" || p.Anthropic != "https://api.aiand.com" || p.Responses != "" {
		t.Fatalf("endpoints: chat=%q responses=%q anthropic=%q", p.Chat, p.Responses, p.Anthropic)
	}
	if pr := Preset("aiand"); pr == nil || pr.Kind != KindRelay || pr.NoKey || len(pr.Regions) != 0 {
		t.Fatalf("preset def: %+v", pr)
	}
	// the URLs a request is sent to, as the gateway joins them to Base
	if got := p.Base(Chat) + "/chat/completions"; got != "https://api.aiand.com/v1/chat/completions" {
		t.Errorf("chat: %q", got)
	}
	if got := p.Base(Anthropic) + "/v1/messages"; got != "https://api.aiand.com/v1/messages" {
		t.Errorf("messages: %q", got)
	}
	if got := p.Base(Responses); got != "" {
		t.Errorf("responses: %q, want none", got)
	}
	p.Key = "sk-test"
	if h := AuthHeaders(p, Chat); h["Authorization"] != "Bearer sk-test" {
		t.Errorf("chat auth: %v", h)
	}
	// ai&'s Messages takes the key as Bearer alone (docs.aiand.com/api/messages)
	if h := AuthHeaders(p, Anthropic); h["Authorization"] != "Bearer sk-test" {
		t.Errorf("messages auth: %v", h)
	}
	if got := p.BillingKind(); got != BillingPAYG {
		t.Errorf("billing: %q, want pay as you go", got)
	}
	if b, err := os.ReadFile("../gui/assets/icons/aiand.svg"); err != nil || !strings.Contains(string(b), `fill="currentColor"`) {
		t.Fatalf("aiand icon missing or not monochrome: %v", err)
	}
	for _, e := range []endpoints{
		{chat: "https://api.aiand.com/v1/"},
		{anthropic: "https://api.aiand.com"},
	} {
		im, why := imported("x", "k", e, nil)
		if why != "" || im.Preset != "aiand" || im.Chat != "https://api.aiand.com/v1" || im.Anthropic != "https://api.aiand.com" {
			t.Fatalf("imported %+v: why=%q p=%+v", e, why, im)
		}
	}
	path := filepath.Join(t.TempDir(), "auth.json")
	if err := os.WriteFile(path, []byte(`{"aiand": {"type": "api", "key": "sk-oc"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	ims, err := readOpenCodeAuth(path)
	if err != nil || len(ims) != 1 || ims[0].Skip != "" || ims[0].Provider.Preset != "aiand" || ims[0].Provider.Key != "sk-oc" {
		t.Fatalf("OpenCode import: err=%v ims=%+v", err, ims)
	}
}

// ai&'s /v1/models (testdata/aiand-models.json, its keyless answer on
// 12-03) is read as any OpenAI-compatible list: every model by its id,
// with its max_output_tokens. Windows, images and levels come from
// models.dev's aiand entry (Catalog).
func TestAiandLiveList(t *testing.T) {
	body, err := os.ReadFile("testdata/aiand-models.json")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" || r.Header.Get("Authorization") != "Bearer k" {
			rw.WriteHeader(http.StatusNotFound)
			return
		}
		rw.Write(body)
	}))
	defer srv.Close()
	old := http.DefaultClient.Transport
	t.Cleanup(func() { http.DefaultClient.Transport = old })
	http.DefaultClient.Transport = rewrite{srv}

	ms, _, err := catalog.FetchAt(context.Background(), "https://api.aiand.com/v1", "k", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]catalog.Model{}
	for _, m := range ms {
		by[m.ID] = m
	}
	if len(by) != 13 {
		t.Fatalf("expected 13 models, got %d: %v", len(by), ms)
	}
	for _, id := range []string{"moonshotai/kimi-k3.1-pro", "zai-org/glm-5.3", "openai/gpt-oss-120b", "google/gemma-4-31b-it"} {
		if _, ok := by[id]; !ok {
			t.Errorf("%s not listed", id)
		}
	}
	if m := by["deepseek-ai/deepseek-v4.1-flash-1017"]; m.Output != 384000 {
		t.Errorf("max_output_tokens not read: %+v", m)
	}
}
