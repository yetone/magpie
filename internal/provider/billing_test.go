package provider

import (
	"fmt"
	"strings"
	"testing"
	"time"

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
// to it by OAuth, a plan until its usage tells a wallet (below), and so is
// every account of the community's own plugins, by a key or not (chen on
// Discord: two relays read "Plan").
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

// An account signed in to somebody else's plugin by the browser, whose usage
// tells money left and no plan's window, is pay as you go (chen on Discord:
// OmniAi's says "余额 12.34 USD" and read "Plan"). It is known from the
// reading held and, after a restart, from the one kept on disk.
func TestBillingKindOfPluginWallet(t *testing.T) {
	isolate(t)
	at := func(id, spec string) Provider {
		return Provider{ID: id, Account: &Account{Agent: "plugin", User: "Me@x.com", pluginKey: id, plugin: &plugin.Provider{
			ID: id, Spec: spec, Methods: []plugin.Method{{Type: "oauth"}, {Type: "api"}}, AuthType: "oauth",
			Accounts: []plugin.Account{{Key: id, Type: "oauth"}},
		}}}
	}
	left, used := 12.34, 40.0
	money := func(unit string) plugin.UsageWindow {
		return plugin.UsageWindow{Name: "账户余额", Balance: &left, Unit: unit}
	}
	today := plugin.UsageWindow{Name: "今日消费", Display: "$0.40", Aside: true}
	week := plugin.UsageWindow{Name: "Weekly", Used: &used}
	const theirs = "magpie-plugin-omniai@1.0.2"
	for i, c := range []struct {
		name, spec string
		usage      *plugin.Usage
		want       string
	}{
		{"not read yet", theirs, nil, BillingPlan},
		{"a wallet, and what was spent today", theirs, &plugin.Usage{Plan: "钱包余额", Balance: "12.34 USD", Windows: []plugin.UsageWindow{money("USD"), today}}, BillingPAYG},
		{"a wallet in yuan", theirs, &plugin.Usage{Windows: []plugin.UsageWindow{money("¥")}}, BillingPAYG},
		{"a wallet beside a plan's week", theirs, &plugin.Usage{Windows: []plugin.UsageWindow{money("USD"), week}}, BillingPlan},
		{"credits", theirs, &plugin.Usage{Windows: []plugin.UsageWindow{money("credits")}}, BillingPlan},
		{"text alone", theirs, &plugin.Usage{Windows: []plugin.UsageWindow{today}}, BillingPlan},
		{"a plan's week", theirs, &plugin.Usage{Windows: []plugin.UsageWindow{week}}, BillingPlan},
		{"said to be a balance", theirs, &plugin.Usage{Kind: "balance", Balance: "12.34 USD"}, BillingPAYG},
		{"said to be a plan", theirs, &plugin.Usage{Kind: "plan", Windows: []plugin.UsageWindow{money("USD")}}, BillingPlan},
		{"the community's", "@magpie-community/opencode-x-auth@0.1.2", &plugin.Usage{Windows: []plugin.UsageWindow{money("USD")}}, BillingPlan},
	} {
		p := at(fmt.Sprintf("wallet%d", i), c.spec)
		if c.usage == nil {
			if got := p.BillingKind(); got != c.want {
				t.Errorf("%s: BillingKind = %q, want %q", c.name, got, c.want)
			}
			continue
		}
		q := quotaOfPlugin(SubscriptionQuota{}, *c.usage)
		key := pluginAgent(*p.Account.plugin) + "/me@x.com"
		loginUsageCache.Lock()
		if loginUsageCache.m == nil {
			loginUsageCache.m = map[string]loginUsageEntry{}
		}
		loginUsageCache.m[key] = loginUsageEntry{at: time.Now(), q: q, read: q}
		loginUsageCache.Unlock()
		if got := p.BillingKind(); got != c.want {
			t.Errorf("%s, held: BillingKind = %q, want %q", c.name, got, c.want)
		}
		loginUsageCache.Lock()
		delete(loginUsageCache.m, key)
		loginUsageCache.Unlock()
		q.Provider = p.ID
		keepLast(q, "Me@x.com")
		lastQuotas.Lock()
		lastQuotas.m, lastQuotas.loaded = nil, false
		lastQuotas.Unlock()
		if got := p.BillingKind(); got != c.want {
			t.Errorf("%s, kept on disk: BillingKind = %q, want %q", c.name, got, c.want)
		}
	}
}

// Volcengine at its Coding Plan with a pay-as-you-go key beside (yckonnnn
// on X) is both; with only another plan's key, a plan still.
func TestBillingKindMixedKeys(t *testing.T) {
	if got := ptrTo(volcMixed()).BillingKind(); got != BillingMixed {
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
