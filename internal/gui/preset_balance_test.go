package gui

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// A partner's preset whose balance magpie looks for (CoreCode, HuAustin
// #9603) is told to the editor as taking a Balance URL and field, and its
// Save writes what the editor sends, a cleared field too; a preset's
// editor that doesn't draw them (a vendor's) keeps what the CLI set.
func TestPresetBalanceQuerySaved(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Cleanup(provider.PartnersForTest([]provider.Partner{{PresetDef: provider.PresetDef{ID: "corecode-test", Name: "CoreCode", Kind: provider.KindPartner}}}))
	mux := http.NewServeMux()
	providerRoutes(mux, nil)
	post := func(body string) {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/provider/save", strings.NewReader(body)))
		if w.Code != 200 {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
	}
	find := func(id string) provider.Provider {
		t.Helper()
		p, err := provider.Find(id)
		if err != nil {
			t.Fatal(err)
		}
		return *p
	}

	cc := provider.Provider{ID: "corecode", Name: "CoreCode", Preset: "corecode-test", Chat: "https://api.corecode.example/v1", Key: "sk-cc"}
	if err := provider.Save(cc); err != nil {
		t.Fatal(err)
	}
	if !providerInfo(find("corecode"), nil).BalanceQuery {
		t.Fatal("a partner's preset magpie probes takes a balance query")
	}
	const u, f = "https://api.corecode.example/api/usage/token", "$(data.user_quota.total_available + data.user_quota.subscription_available) / 500000"
	head := `{"id":"corecode","from":"corecode","name":"CoreCode","preset":"corecode-test","key":"","chat":"https://api.corecode.example/v1","models":[],"headers":{},`
	post(head + `"balanceURL":"` + u + `","balancePath":"` + f + `","balanceMethod":"","presetBalance":true}`)
	if p := find("corecode"); p.BalanceURL != u || p.BalancePath != f {
		t.Fatalf("set: %q %q", p.BalanceURL, p.BalancePath)
	}
	// still one with the URL its own
	if !providerInfo(find("corecode"), nil).BalanceQuery {
		t.Error("a set Balance URL still drawn")
	}
	// the field cleared in the editor: gone, the URL kept
	post(head + `"balanceURL":"` + u + `","balancePath":"","balanceMethod":"","presetBalance":true}`)
	if p := find("corecode"); p.BalanceURL != u || p.BalancePath != "" {
		t.Errorf("field cleared: %q %q", p.BalanceURL, p.BalancePath)
	}
	// both cleared: back to the one magpie finds
	post(head + `"balanceURL":"","balancePath":"","balanceMethod":"","presetBalance":true}`)
	if p := find("corecode"); p.BalanceURL != "" || p.BalancePath != "" {
		t.Errorf("both cleared: %q %q", p.BalanceURL, p.BalancePath)
	}

	// a vendor's preset: not drawn, and a Save that says presetBalance
	// (an old page's or a hand-made request's) still keeps the CLI's
	ds, err := provider.FromPreset("deepseek")
	if err != nil {
		t.Fatal(err)
	}
	ds.Key, ds.BalanceURL, ds.BalancePath = "sk-ds", "https://my.example.com/balance", "data.left"
	if err := provider.Save(ds); err != nil {
		t.Fatal(err)
	}
	if providerInfo(find("deepseek"), nil).BalanceQuery {
		t.Error("a vendor's preset takes no balance query")
	}
	post(`{"id":"deepseek","from":"deepseek","name":"DeepSeek","preset":"deepseek","key":"","chat":"` + ds.Chat + `","models":[],"headers":{},"balanceURL":"","balancePath":"","presetBalance":true}`)
	if p := find("deepseek"); p.BalanceURL != ds.BalanceURL || p.BalancePath != ds.BalancePath {
		t.Errorf("vendor's kept: %q %q", p.BalanceURL, p.BalancePath)
	}
}
