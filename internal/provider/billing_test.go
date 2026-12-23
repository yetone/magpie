package provider

import (
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/plugin"
)

// billAt is a provider of preset id sitting at its region rid's endpoints.
func billAt(t *testing.T, id, rid string) Provider {
	t.Helper()
	pr := Preset(id)
	if pr == nil {
		t.Fatalf("no preset %s", id)
	}
	p := Provider{ID: id, Name: pr.Name, Preset: id, Chat: pr.Chat, Responses: pr.Responses, Anthropic: pr.Anthropic, Key: "k"}
	for _, r := range pr.Regions {
		if r.ID == rid {
			p.Chat, p.Responses, p.Anthropic = r.Chat, r.Responses, r.Anthropic
			return p
		}
	}
	if rid != "" {
		t.Fatalf("%s has no region %s", id, rid)
	}
	return p
}

// A provider says whether it is on a plan or pay as you go (EV_John_Liu
// on X): by the endpoints it sits at, a signed-in account, a plan's own
// preset, or the user's word, which stands.
func TestBillingKind(t *testing.T) {
	cases := []struct {
		name string
		p    Provider
		want string
	}{
		{"GLM Coding Plan", billAt(t, "zhipu", "coding"), BillingPlan},
		{"GLM pay as you go", billAt(t, "zhipu", "api"), BillingPAYG},
		{"Step Plan", billAt(t, "stepfun", "plan"), BillingPlan},
		{"Kimi Code", billAt(t, "kimi-code", ""), BillingPlan},
		{"OpenRouter", billAt(t, "openrouter", ""), BillingPAYG},
		{"DeepSeek", billAt(t, "deepseek", ""), BillingPAYG},
		{"MiniMax: one endpoint for both", billAt(t, "minimax", ""), ""},
		{"Ollama on this computer", billAt(t, "ollama", ""), ""},
		{"Strata on this computer", billAt(t, "strata", ""), ""},
		{"Magnitude on this computer", billAt(t, "magnitude", ""), ""},
		{"added by its address", Provider{ID: "x", Name: "X", Chat: "https://x.example/v1", Key: "k"}, ""},
		{"signed-in account", Provider{ID: "codex", Name: "Codex", Account: &Account{}}, BillingPlan},
		{"user says pay as you go", func() Provider { p := billAt(t, "zhipu", "coding"); p.Billing = BillingPAYG; return p }(), BillingPAYG},
		{"user says plan of a relay", func() Provider { p := billAt(t, "openrouter", ""); p.Billing = BillingPlan; return p }(), BillingPlan},
		{"user's word on an unknown one", Provider{ID: "x", Name: "X", Chat: "https://x.example/v1", Billing: BillingPlan}, BillingPlan},
	}
	for _, c := range cases {
		if got := c.p.BillingKind(); got != c.want {
			t.Errorf("%s: BillingKind = %q, want %q", c.name, got, c.want)
		}
	}
}

// An API key given to somebody else's plugin is pay as you go; signed in
// to it by OAuth, a plan, and so is every account of the community's own
// plugins, by a key or not (chen on Discord: two relays read "Plan").
func TestBillingKindOfPlugins(t *testing.T) {
	key, oauth := plugin.Method{Type: "api"}, plugin.Method{Type: "oauth"}
	at := func(id, spec, login string, methods ...plugin.Method) Provider {
		return Provider{ID: id, Account: &Account{Agent: "plugin", User: "me", pluginKey: login, plugin: &plugin.Provider{
			ID: id, Spec: spec, Methods: methods, AuthType: "api",
			Accounts: []plugin.Account{{Key: id, Type: "api"}, {Key: id + "#2", Type: "oauth"}},
		}}}
	}
	said := func(p Provider, b string) Provider { p.Billing = b; return p }
	for _, c := range []struct {
		name string
		p    Provider
		want string
	}{
		{"a relay's plugin, by key", at("xingchi", "xingchi-magpie-bridge@0.1.1", "xingchi", key), BillingPAYG},
		{"from a folder", at("xingchi", "/Users/me/xingchi", "xingchi", key), BillingPAYG},
		{"by key or OAuth, this one by key", at("xingchi", "xingchi", "xingchi", oauth, key), BillingPAYG},
		{"by key or OAuth, this one by OAuth", at("xingchi", "xingchi", "xingchi#2", oauth, key), BillingPlan},
		{"an account not listed, the provider's own", at("xingchi", "xingchi", "", key), BillingPAYG},
		{"by OAuth, its token kept as a key", at("some-sub", "some-sub-auth", "some-sub", oauth), BillingPlan},
		{"no key asked", at("some-cli", "some-cli-auth", "some-cli", plugin.Method{Type: "api", Keyless: true}), BillingPlan},
		{"the community's, by key", at("agnes", "@magpie-community/opencode-agnes-auth@0.1.2", "agnes", key), BillingPlan},
		{"in a retired built-in's place", at("kiro", "my-kiro", "kiro", key), BillingPlan},
		{"the user says plan", said(at("xingchi", "xingchi", "xingchi", key), BillingPlan), BillingPlan},
	} {
		if got := c.p.BillingKind(); got != c.want {
			t.Errorf("%s: BillingKind = %q, want %q", c.name, got, c.want)
		}
	}
}

// Volcengine at its Coding Plan with a pay-as-you-go key beside (yckonnnn
// on X) is both; with only another plan's key, a plan still.
func TestBillingKindMixedKeys(t *testing.T) {
	if got := volcMixed().BillingKind(); got != BillingMixed {
		t.Fatalf("coding plan + pay-as-you-go key: %q, want mixed", got)
	}
	p := volcMixed()
	p.Keys = []KeyAccount{{Key: "k-agent", Plan: "agent"}}
	if got := p.BillingKind(); got != BillingPlan {
		t.Fatalf("coding + agent plan keys: %q, want plan", got)
	}
	p.Keys = []KeyAccount{{Key: "k-api", Plan: "api", Off: true}}
	if got := p.BillingKind(); got != BillingPlan {
		t.Fatalf("pay-as-you-go key switched off: %q, want plan", got)
	}
}

// Every preset region named as a plan or as pay as you go reads so at its
// own endpoints, and the lists name presets that exist.
func TestBillingEveryRegion(t *testing.T) {
	for id := range planPresets {
		if Preset(id) == nil {
			t.Errorf("planPresets names no preset %s", id)
		}
	}
	for id := range unsaidPresets {
		if Preset(id) == nil {
			t.Errorf("unsaidPresets names no preset %s", id)
		}
	}
	for _, pr := range Presets() {
		if unsaidPresets[pr.ID] || strings.HasSuffix(pr.ID, "-decision") || (pr.Kind != KindVendor && pr.Kind != KindRelay) {
			continue
		}
		for _, r := range pr.Regions {
			p := billAt(t, pr.ID, r.ID)
			if p.regionOf(&pr) == nil || p.regionOf(&pr).ID != r.ID {
				continue // two regions at one endpoint: told apart elsewhere
			}
			want := regionBilling(&r)
			if want == "" {
				want = BillingPAYG
			}
			if planPresets[pr.ID] {
				want = BillingPlan
			}
			if got := p.BillingKind(); got != want {
				t.Errorf("%s at %s (%q): %q, want %q", pr.ID, r.ID, r.Name, got, want)
			}
		}
	}
}
