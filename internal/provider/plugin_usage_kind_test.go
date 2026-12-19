package provider

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/testenv"
)

// A plugin's auth.usage can declare kind "balance", "plan" or "subscription"
// so prepaid-wallet accounts report kind: "balance" in magpie quota --json,
// GET /v1/magpie/quotas and shared remote cards (#10794). Omitted or unknown
// values keep the default "subscription".
func TestPluginUsageKind(t *testing.T) {
	now := time.Now()
	read := func(raw string) SubscriptionQuota {
		t.Helper()
		var u plugin.Usage
		if err := json.Unmarshal([]byte(raw), &u); err != nil {
			t.Fatal(err)
		}
		return quotaOfPlugin(SubscriptionQuota{Provider: "wallet-plugin", Name: "Wallet", User: "u"}, u)
	}

	cases := []struct {
		name     string
		raw      string
		wantCard string
		wantRep  string
	}{
		{"balance", `{"kind":"balance","windows":[{"name":"Balance","balance":123.45,"unit":"USD"}]}`, "balance", "balance"},
		{"plan", `{"kind":"plan","windows":[{"name":"Month","used":40}]}`, "plan", "plan"},
		{"subscription", `{"kind":"subscription","windows":[{"name":"5 hours","used":10}]}`, "subscription", "subscription"},
		{"omitted", `{"windows":[{"name":"Balance","balance":50,"unit":"USD"}]}`, "", "subscription"},
		{"unknown", `{"kind":"wallet","windows":[{"name":"Balance","balance":50,"unit":"USD"}]}`, "", "subscription"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			q := read(tc.raw)
			if q.Kind != tc.wantCard {
				t.Fatalf("SubscriptionQuota.Kind = %q, want %q", q.Kind, tc.wantCard)
			}
			rep := quotaReport([]SubscriptionQuota{q}, nil, nil, now)
			if len(rep) != 1 || rep[0].Kind != tc.wantRep {
				t.Fatalf("quotaReport Kind = %+v, want %q", rep, tc.wantRep)
			}
		})
	}

	// Routing still reads the wallet's balance when kind is "balance".
	bal := read(`{"kind":"balance","windows":[{"name":"Balance","balance":123.45,"unit":"USD"}]}`)
	a, ok := routedAllowance("plugin:wallet", "u", bal, now)
	if !ok {
		t.Fatal("balance-kind wallet account not known to routing")
	}
	if left, unit, ok := a.Left(""); !ok || left != 123.45 || unit != "USD" {
		t.Fatalf("Left = %v %q %v, want 123.45 USD true", left, unit, ok)
	}

	// CachedCards (used by KeptQuotaReport and remote card sharing) preserves
	// a plugin's declared kind instead of overwriting it with "subscription".
	claudeHome(t)
	subscriptionUsageCache.Lock()
	oldData := subscriptionUsageCache.data
	subscriptionUsageCache.data = []SubscriptionQuota{bal}
	subscriptionUsageCache.Unlock()
	t.Cleanup(func() {
		subscriptionUsageCache.Lock()
		subscriptionUsageCache.data = oldData
		subscriptionUsageCache.Unlock()
	})

	cached := CachedCards(now)
	var found *SubscriptionQuota
	for i := range cached {
		if cached[i].Provider == "wallet-plugin" && cached[i].User == "u" {
			found = &cached[i]
			break
		}
	}
	if found == nil || found.Kind != "balance" {
		t.Fatalf("CachedCards did not preserve kind=balance: %+v", cached)
	}
	kept := KeptQuotaLines(now)
	var foundRep *Quota
	for i := range kept {
		if kept[i].Provider == "wallet-plugin" && kept[i].User == "u" {
			foundRep = &kept[i]
			break
		}
	}
	if foundRep == nil || foundRep.Kind != "balance" {
		t.Fatalf("KeptQuotaLines did not preserve kind=balance: %+v", kept)
	}
}

// Through the plugin host: auth.usage's kind reaches magpie only for the three
// valid values ("subscription", "plan", "balance") and flows to quotaReport.
func TestPluginHostPassesUsageKindOn(t *testing.T) {
	bun := testenv.Bun(t)
	home := claudeHome(t)
	t.Setenv("MAGPIE_BUN", bun)
	t.Cleanup(plugin.Settle)
	ForgetAccounts()
	t.Cleanup(ForgetAccounts)

	dir := filepath.Join(home, "walletplug")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	plugPath := filepath.Join(dir, "index.js")
	src := `export default async () => ({
  auth: {
    provider: "walletplug",
    methods: [{ type: "api", label: "Key" }],
    async usage(getAuth) {
      const a = await getAuth()
      const k = a?.access || ""
      if (k === "bal") return { kind: "balance", user: "bal@test", windows: [{ name: "Balance", balance: 123.45, unit: "USD" }] }
      if (k === "plan") return { kind: "plan", user: "plan@test", windows: [{ name: "Month", used: 25 }] }
      if (k === "bad") return { kind: "wallet", user: "bad@test", windows: [{ name: "Balance", balance: 10, unit: "USD" }] }
      return { user: "def@test", windows: [{ name: "Balance", balance: 20, unit: "USD" }] }
    },
  },
  config(cfg) {
    cfg.provider.walletplug = {
      npm: "@ai-sdk/openai",
      api: "http://127.0.0.1:1/v1",
      models: { m: { name: "M" } },
    }
  },
})
`
	if err := os.WriteFile(plugPath, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if _, err := plugin.Add(ctx, plugPath); err != nil {
		t.Fatal(err)
	}
	exp := time.Now().Add(time.Hour).UnixMilli()
	for _, k := range []string{"bal", "plan", "bad", "def"} {
		if err := plugin.Restore(ctx, "walletplug", "walletplug:"+k+"@test", map[string]any{"type": "oauth", "access": k, "refresh": k, "expires": exp, "email": k + "@test"}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := plugin.Providers(ctx); err != nil {
		t.Fatal(err)
	}
	got := LoginUsage(ctx, "plugin:walletplug")
	want := map[string]struct{ card, rep string }{
		"bal@test":  {"balance", "balance"},
		"plan@test": {"plan", "plan"},
		"bad@test":  {"", "subscription"},
		"def@test":  {"", "subscription"},
	}
	var qs []SubscriptionQuota
	for user, w := range want {
		q, ok := got[user]
		if !ok {
			t.Fatalf("missing usage for %s in %+v", user, got)
		}
		if q.Kind != w.card {
			t.Errorf("%s: SubscriptionQuota.Kind = %q, want %q", user, q.Kind, w.card)
		}
		qs = append(qs, q)
	}
	rep := quotaReport(qs, nil, nil, time.Now())
	byUser := map[string]Quota{}
	for _, r := range rep {
		byUser[r.User] = r
	}
	for user, w := range want {
		if byUser[user].Kind != w.rep {
			t.Errorf("%s: Quota.Kind = %q, want %q", user, byUser[user].Kind, w.rep)
		}
	}
}
