package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
)

// NVIDIA NIM and 魔搭 ModelScope are presets (#197): chat completions (and
// Responses at ModelScope), no Anthropic endpoint, their models.dev
// catalogs, and an entry imported at their base URLs is the preset.
func TestNvidiaModelScopePresets(t *testing.T) {
	for _, c := range []struct {
		id, name, icon, catalog, chat, responses, keys string
	}{
		{"nvidia", "NVIDIA NIM", "nvidia-color", "nvidia", "https://integrate.api.nvidia.com/v1", "", "https://build.nvidia.com/settings/api-keys"},
		{"modelscope", "ModelScope", "modelscope-color", "modelscope", "https://api-inference.modelscope.cn/v1", "https://api-inference.modelscope.cn/v1", "https://modelscope.cn/my/myaccesstoken"},
	} {
		p, err := FromPreset(c.id)
		if err != nil {
			t.Fatal(err)
		}
		if p.Name != c.name || p.Icon != c.icon || p.Catalog != c.catalog || p.KeysURL != c.keys {
			t.Fatalf("%s: %+v", c.id, p)
		}
		if p.Chat != c.chat || p.Responses != c.responses || p.Anthropic != "" {
			t.Fatalf("%s endpoints: %q %q %q", c.id, p.Chat, p.Responses, p.Anthropic)
		}
		if pr := Preset(c.id); pr.Kind != KindRelay || pr.NoKey {
			t.Fatalf("%s: %+v", c.id, pr)
		}
		im, _ := imported("x", "k", endpoints{chat: c.chat + "/"}, nil)
		if im.Preset != c.id || im.Icon != c.icon {
			t.Fatalf("%s imported: %+v", c.id, im)
		}
	}
	// ModelScope is not DashScope: the Qwen presets stay where they were
	if Preset("qwen-cn").Chat != "https://dashscope.aliyuncs.com/compatible-mode/v1" {
		t.Fatal("qwen-cn moved")
	}
}

// Their /v1/models, as each answers it: NVIDIA's embedding models are kept
// for /v1/embeddings, out of the chat models (#5339); ModelScope's rows
// (object "") are kept.
func TestNvidiaModelScopeLiveList(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" || r.Header.Get("Authorization") != "Bearer k" {
			rw.WriteHeader(http.StatusUnauthorized)
			return
		}
		rw.Write([]byte(`{"object":"list","data":[
{"id":"deepseek-ai/deepseek-v4-pro","object":"model","created":735790403,"owned_by":"deepseek-ai"},
{"id":"nvidia/nemotron-3-embed-1b","object":"model","created":735790403,"owned_by":"nvidia"},
{"id":"ZhipuAI/GLM-5.2","object":"","owned_by":"system","created":1785767088}]}`))
	}))
	defer srv.Close()
	ms, _, err := catalog.FetchAt(context.Background(), srv.URL+"/v1", "k", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if chat := catalog.Chat(ms); len(chat) != 2 || chat[0].ID != "deepseek-ai/deepseek-v4-pro" || chat[1].ID != "ZhipuAI/GLM-5.2" {
		t.Fatalf("%+v", ms)
	}
	if len(ms) != 3 || ms[1].ID != "nvidia/nemotron-3-embed-1b" || ms[1].Serves != catalog.ServesEmbedding {
		t.Fatalf("the embedding model: %+v", ms)
	}
}

// ModelScope Global (devjia on Discord) is modelscope.ai, another account
// with tokens and Magicubes of its own at api-inference.modelscope.ai: a
// region of the preset beside China's, its endpoints, key page, docs and
// balance its own, priced in dollars, and still ModelScope's API (its
// Responses tell the cache, its images are tasks). A ModelScope provider
// saved before the regions sits at China's, as it did, and a key may be on
// the other site's (KeyPlans).
func TestModelScopeGlobal(t *testing.T) {
	g, err := ParseImport("magpie://import?preset=modelscope&region=intl")
	if err != nil {
		t.Fatal(err)
	}
	if g.ID != "modelscope" || g.Chat != "https://api-inference.modelscope.ai/v1" || g.Responses != "https://api-inference.modelscope.ai/v1" ||
		g.KeysURL != "https://modelscope.ai/my/myaccesstoken" || g.Website != "https://modelscope.ai/docs/model-service/API-Inference/intro" {
		t.Fatalf("global: %+v", g)
	}
	if src, ok := balanceSourceOf(g); !ok || src.url != "https://modelscope.ai/openapi/v1/magicubes/balance" {
		t.Fatalf("global balance: %+v %v", src, ok)
	}
	if g.PricesInYuan() {
		t.Error("ModelScope Global priced in yuan")
	}
	if !g.ResponsesTellsCache() {
		t.Error("ModelScope Global's Responses don't tell the cache")
	}
	pr := Preset("modelscope")
	if r := g.regionOf(pr); r == nil || r.ID != "intl" {
		t.Fatalf("global sits at %+v", r)
	}
	if !pr.KeyPlans {
		t.Error("a key can't say it is the other site's")
	}
	// one saved before: the preset's endpoints, China's
	old := Provider{ID: "modelscope", Preset: "modelscope", Chat: "https://api-inference.modelscope.cn/v1", Responses: "https://api-inference.modelscope.cn/v1", Key: "ms-old"}
	if r := old.regionOf(pr); r == nil || r.ID != "cn" {
		t.Fatalf("one saved before sits at %+v", r)
	}
	if src, ok := balanceSourceOf(old); !ok || src.url != "https://modelscope.cn/openapi/v1/magicubes/balance" {
		t.Fatalf("China balance: %+v %v", src, ok)
	}
	if !old.PricesInYuan() {
		t.Error("ModelScope China not priced in yuan")
	}
	// a Global key on it is asked at the global site
	if k := old.atKeyPlan("intl"); k.Chat != "https://api-inference.modelscope.ai/v1" || k.Responses != "https://api-inference.modelscope.ai/v1" {
		t.Fatalf("a Global key at %q %q", k.Chat, k.Responses)
	}
	// an entry imported at the global base URL is the preset, at its region
	im, _ := imported("x", "k", endpoints{chat: "https://api-inference.modelscope.ai/v1/"}, nil)
	if im.Preset != "modelscope" || im.Chat != "https://api-inference.modelscope.ai/v1" {
		t.Fatalf("imported: %+v", im)
	}
}
