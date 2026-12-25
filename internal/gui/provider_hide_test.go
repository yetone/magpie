package gui

import (
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// Hide accounts hides a provider's name the user wrote, its id and the
// addresses the user gave it (canlee886 on X, again on the versions from
// v0.1.5703, which hid no name: "azure-…" named for an Azure resource),
// never a preset's own address nor a name of vendors' words alone: chen
// in #help (v0.1.5692) couldn't tell whose plan Routing's group card
// showed with "Opencode", an OpenCode Go key, blurred.
func TestHideWordsAreTheUsersOwn(t *testing.T) {
	cases := []struct {
		name string
		p    provider.Provider
		want []string
	}{
		{"a preset as it came", provider.Provider{ID: "deepseek", Name: "DeepSeek", Preset: "deepseek", Chat: "https://api.deepseek.com/v1"}, nil},
		{"a preset's second, numbered by magpie", provider.Provider{ID: "deepseek-2", Name: "DeepSeek 2", Preset: "deepseek", Chat: "https://api.deepseek.com/v1"}, nil},
		{"a preset the user named", provider.Provider{ID: "deepseek-alice", Name: "DeepSeek · alice 剩200", Preset: "deepseek", Chat: "https://api.deepseek.com/v1"},
			[]string{"DeepSeek · alice 剩200", "deepseek-alice"}},
		{"OpenCode Go, named by the user", provider.Provider{ID: "opencode", Name: "Opencode", Preset: "opencode-go", Chat: "https://opencode.ai/zen/go/v1"}, nil},
		{"a custom relay", provider.Provider{ID: "bob-relay", Name: "bob 的中转 Plus", Chat: "https://Relay.Example.com/v1/", Anthropic: "https://relay.example.com"},
			[]string{"bob 的中转 Plus", "bob-relay", "https://Relay.Example.com/v1", "Relay.Example.com", "relay.example.com", "https://relay.example.com"}},
		// canlee886's: Azure resources named by the user
		{"Azure, named for its resource", provider.Provider{ID: "azure-contoso-eus2", Name: "azure-contoso-eus2", Preset: provider.AzurePreset, Chat: "https://contoso-eus2.openai.azure.com/openai/v1"},
			[]string{"azure-contoso-eus2", "https://contoso-eus2.openai.azure.com/openai/v1", "contoso-eus2.openai.azure.com"}},
		{"Azure, its name a team's", provider.Provider{ID: "az-ft-lab", Name: "Az-FT lab", Preset: provider.AzurePreset, Chat: "https://ftlab.cognitiveservices.azure.com/openai/v1"},
			[]string{"Az-FT lab", "az-ft-lab", "https://ftlab.cognitiveservices.azure.com/openai/v1", "ftlab.cognitiveservices.azure.com"}},
		{"Azure, as the preset names it", provider.Provider{ID: "azure-2", Name: "Azure OpenAI 2", Preset: provider.AzurePreset, Chat: "https://contoso.openai.azure.com/openai/v1"},
			[]string{"https://contoso.openai.azure.com/openai/v1", "contoso.openai.azure.com"}},
		{"a custom provider named after a preset, at its address", provider.Provider{ID: "openai-2", Name: "OpenAI", Chat: "https://api.openai.com/v1"}, nil},
		{"a local server, nameless", provider.Provider{ID: "custom", Name: "custom", Chat: "http://localhost:11434/v1"}, nil},
		{"a local server by its address", provider.Provider{ID: "custom-2", Name: "Mine", Chat: "http://127.0.0.1:8080/v1"}, []string{"Mine"}},
		{"a preset pointed at the user's own server", provider.Provider{ID: "remote-magpie", Name: "Remote magpie", Preset: provider.RemoteMagpiePreset, Chat: "http://10.0.0.7:3425/v1", Addresses: []string{"http://home.example.net:3425"}},
			[]string{"http://10.0.0.7:3425/v1", "10.0.0.7:3425", "http://home.example.net:3425", "home.example.net:3425"}},
		// magpie's own name is on every page (chen on Discord)
		{"another magpie, by its name", provider.Provider{ID: "magpie", Name: "magpie", Chat: "http://192.168.1.9:3425/v1"},
			[]string{"http://192.168.1.9:3425/v1", "192.168.1.9:3425"}},
		{"another magpie, named by the user", provider.Provider{ID: "magpie-attic", Name: "Magpie attic", Chat: "http://magpie:3425/v1"},
			[]string{"Magpie attic", "magpie-attic", "http://magpie:3425/v1", "magpie:3425"}},
		// a Docker service's name is a word, not an address (chen in #help)
		{"a server by its Docker service name", provider.Provider{ID: "oc", Name: "OC", Chat: "http://opencode:4000/v1", Anthropic: "http://new-api/v1"},
			[]string{"OC", "oc", "http://opencode:4000/v1", "opencode:4000", "http://new-api/v1"}},
		// vendors by their Chinese names (0xBCD18E on X), alone, run together
		// and with a number; with a word of the user's they hide as before
		{"a preset by the name the page gives it in Chinese", provider.Provider{ID: "volcengine", Name: "火山方舟", Preset: "volcengine", Chat: "https://ark.cn-beijing.volces.com/api/v3"}, nil},
		{"a vendor's Chinese name and its model's", provider.Provider{ID: "zhipu", Name: "智谱GLM 2", Preset: "zhipu", Chat: "https://open.bigmodel.cn/api/paas/v4"}, nil},
		{"two Chinese names run together", provider.Provider{ID: "bailian-token-plan", Name: "阿里云百炼", Preset: "bailian-token-plan"}, nil},
		{"a vendor's Chinese name and the user's word", provider.Provider{ID: "zhipu", Name: "智谱王明", Preset: "zhipu"}, []string{"智谱王明"}},
		{"a vendor's Chinese name and what it is for", provider.Provider{ID: "zhipu-2", Name: "智谱 备用", Preset: "zhipu"}, []string{"智谱 备用"}},
		{"a word that may be a nickname", provider.Provider{ID: "xiaomi", Name: "小米", Preset: "xiaomi"}, []string{"小米"}},
		{"a sign-in's provider", provider.Provider{ID: "codex", Name: "Codex · alice", Account: &provider.Account{}}, nil},
	}
	for _, c := range cases {
		if got := hideWords(c.p); !slices.Equal(got, c.want) {
			t.Errorf("%s: hideWords = %q, want %q", c.name, got, c.want)
		}
	}
	// a name of vendors' words alone is never among them: it says whose
	// plan a row is (chen in #help)
	for _, c := range cases {
		if ownName(c.p.Name) {
			continue
		}
		for _, w := range hideWords(c.p) {
			if w == c.p.Name || strings.EqualFold(w, c.p.ID) {
				t.Errorf("%s: hideWords hides its name or id %q", c.name, w)
			}
		}
	}
}

// A partner preset fetched from the partners feed (such as WandAPI) is a
// vendor, not a name or address the user made up (chen on Discord): its
// own name, id, endpoints and siteHost stay in sight under Hide accounts,
// even when the partners list loads after hideWords has already run once,
// while a name the user added to it still hides.
func TestHideWordsKeepsPartnerPresetsInSight(t *testing.T) {
	// Warm the cache before any partner is loaded to prove dynamic updates invalidate it.
	_ = hideWords(provider.Provider{ID: "deepseek", Name: "DeepSeek", Preset: "deepseek", Chat: "https://api.deepseek.com/v1"})

	restore := provider.PartnersForTest([]provider.Partner{{
		PresetDef: provider.PresetDef{
			ID:        "wandapi",
			Name:      "WandAPI",
			Chat:      "https://api.wandapi.ai/v1",
			Anthropic: "https://api.wandapi.ai",
			Website:   "https://usemagpie.ai/go/wandapi/site",
			SiteHost:  "wandapi.ai",
		},
	}})
	defer restore()

	cases := []struct {
		name string
		p    provider.Provider
		want []string
	}{
		{"partner as it came", provider.Provider{ID: "wandapi", Name: "WandAPI", Preset: "wandapi", Chat: "https://api.wandapi.ai/v1", Gemini: "https://api.wandapi.ai", Website: "https://wandapi.ai"}, nil},
		{"partner's second, numbered by magpie", provider.Provider{ID: "wandapi-2", Name: "WandAPI 2", Preset: "wandapi", Chat: "https://api.wandapi.ai/v1"}, nil},
		{"partner named by the user", provider.Provider{ID: "wandapi-alice", Name: "WandAPI · alice", Preset: "wandapi", Chat: "https://api.wandapi.ai/v1"}, []string{"WandAPI · alice", "wandapi-alice"}},
		{"partner asked for decisions at user's private host", provider.Provider{ID: "wandapi", Name: "WandAPI", Preset: "wandapi", Chat: "https://api.wandapi.ai/v1", Decisions: "https://my-decider.example.com/v1"}, []string{"https://my-decider.example.com/v1", "my-decider.example.com"}},
		{"partner asked for decisions at OpenAI", provider.Provider{ID: "wandapi", Name: "WandAPI", Preset: "wandapi", Chat: "https://api.wandapi.ai/v1", Decisions: "https://api.openai.com/v1"}, nil},
		{"partner pointed at user's private host", provider.Provider{ID: "wandapi", Name: "WandAPI", Preset: "wandapi", Chat: "https://my-proxy.example.com/v1"}, []string{"https://my-proxy.example.com/v1", "my-proxy.example.com"}},
	}
	for _, c := range cases {
		if got := hideWords(c.p); !slices.Equal(got, c.want) {
			t.Errorf("%s: hideWords = %q, want %q", c.name, got, c.want)
		}
	}
}
