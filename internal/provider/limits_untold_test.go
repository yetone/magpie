package provider

import "testing"

// Whose limits magpie knows nothing of: a provider the user added and a
// relay's or partner's key, not a vendor's own API, though given as a
// custom provider, nor a plan, a plugin's account or another magpie.
func TestLimitsUntold(t *testing.T) {
	custom := func(chat string) Provider { return Provider{ID: "mine", Key: "k", Chat: chat} }
	for _, x := range []struct {
		name string
		p    Provider
		want bool
	}{
		{"custom", custom("https://relay.example/v1"), true},
		{"custom, a local aggregator", custom("http://127.0.0.1:8317/v1"), true},
		{"custom, Anthropic only", Provider{ID: "mine", Key: "k", Anthropic: "https://relay.example"}, true},
		{"a relay's preset", Provider{ID: "siliconflow", Preset: "siliconflow", Key: "k", Chat: "https://api.siliconflow.cn/v1"}, true},
		{"a partner's preset", Provider{ID: "aigocode", Preset: "aigocode", Key: "k"}, true},
		{"custom at a relay's host", custom("https://api.siliconflow.cn/v1"), true},
		{"Fireworks", Provider{ID: "fireworks", Preset: "fireworks", Key: "k", Chat: "https://api.fireworks.ai/inference/v1"}, true},
		{"Fireworks Nexus", Provider{ID: "fireworks-nexus", Preset: "fireworks-nexus", Key: "k", Chat: "https://api.fireworks.ai/inference/v1"}, true},

		{"a vendor's preset", Provider{ID: "deepseek", Preset: "deepseek", Key: "k", Chat: "https://api.deepseek.com"}, false},
		{"custom at a vendor's host", custom("https://api.deepseek.com/v1"), false},
		{"custom, one of its bases a vendor's", Provider{ID: "mine", Key: "k", Chat: "https://relay.example/v1", Anthropic: "https://api.anthropic.com"}, false},
		{"custom at OpenRouter", custom("https://openrouter.ai/api/v1"), false},
		{"OpenRouter", Provider{ID: "openrouter", Preset: "openrouter", Key: "k", Chat: "https://openrouter.ai/api/v1"}, false},
		{"OpenCode Go", Provider{ID: "opencode-go", Preset: "opencode-go", Key: "k", Chat: "https://opencode.ai/zen/go/v1"}, false},
		{"custom at GLM's Coding Plan", custom("https://open.bigmodel.cn/api/coding/paas/v4"), false},
		{"custom at DashScope", custom("https://dashscope.aliyuncs.com/compatible-mode/v1"), false},
		{"another magpie", Provider{ID: "home", Preset: RemoteMagpiePreset, Key: "k", Chat: "http://192.168.1.2:3425/v1"}, false},
		{"a subscription", Provider{ID: "claude", Account: &Account{Agent: "claude", User: "a@example.com"}}, false},
		{"a plugin's account", Provider{ID: "grok", Account: &Account{Agent: "plugin", User: "a@example.com"}}, false},
	} {
		if got := x.p.LimitsUntold(); got != x.want {
			t.Errorf("%s: %v, want %v", x.name, got, x.want)
		}
	}
}
