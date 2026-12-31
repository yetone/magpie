package gateway

import (
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// #8661: the plugin's usage window names its own model, while requests
// and usage records name the id the user lists it by
func TestListedWindowRoutingAndCaps(t *testing.T) {
	fresh(t)
	forgetRouting()
	st := settings.Load()
	st.ModelIDs = map[string]string{
		"relay/claude-opus-5.5": "openrouter-4o",
		"relay/my-free":         "openrouter-free",
		"keys/my-model":         "vendor-model",
	}
	if err := settings.Save(st); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	reset := now.Add(3 * 24 * time.Hour).UTC().Format(time.RFC3339)
	window := func(used, scope string) string {
		return `{"name":"Week","used":` + used + `,"span":604800,"resetsAt":"` + reset + `",` + scope + `}`
	}
	allowance := func(windows string) provider.Allowance {
		return provider.PluginAllowanceForTest([]byte(`{"windows":[`+windows+`]}`), now)
	}
	scope := `"models":["openrouter-4o","openrouter-max"]`
	readings := map[string]provider.Allowance{
		"spent":   allowance(window("100", scope)),
		"room":    allowance(window("10", scope)),
		"near":    allowance(window("78", scope)),
		"pooled":  allowance(`{"name":"5 hours","used":10,"span":18000},` + window("100", scope)),
		"credits": allowance(window("100", scope+`,"credits":true`)),
		"paid":    allowance(window("100", `"notModels":["openrouter-free"]`)),
	}
	old := allowances
	t.Cleanup(func() { allowances = old })
	allowances = func(agent string) map[string]provider.Allowance {
		if agent == "plugin:relay" {
			return readings
		}
		return nil
	}
	cand := func(user, model string) candidate {
		return candidate{p: provider.Provider{ID: "relay", Account: &provider.Account{Agent: "plugin:relay", User: user}}, model: model, rest: "relay#" + user}
	}
	p := provider.Provider{ID: "relay"}
	for _, model := range []string{"claude-opus-5.5", "openrouter-4o"} {
		t.Run(model, func(t *testing.T) {
			spent := cand("spent", model)
			out, wg := weigh(p, []candidate{spent, cand("room", model)}, model, provider.Chat)
			if out[0].p.Account.User != "room" {
				t.Errorf("first account = %s, want room", out[0].p.Account.User)
			}
			if w := weighed(spent, p, wg, false, provider.Chat); !w.Known || w.Used != 100 {
				t.Errorf("spent account traced as known=%v used=%v, want true 100", w.Known, w.Used)
			}
			if got := spent.full(now); got.IsZero() {
				t.Error("the used-up plugin week did not hold its model")
			}
			capped := p
			capped.AccountCaps = map[string]int{"spent": 80}
			if h := capHeld(&capped, &spent.p, model, now); h == nil || h.cap != 80 || h.used != 100 {
				t.Errorf("capHeld = %+v, want cap 80 used 100", h)
			}
			near := cand("near", model)
			near.p.AccountCaps = map[string]int{"near": 80}
			if used, ok := nearCapOf(&near, now, 5); !ok || used != 78 {
				t.Errorf("nearCapOf = %v %v, want 78 true", used, ok)
			}
			srv := New()
			if used, _, ok := srv.nearCapOf(&near, now); !ok || used != 78 {
				t.Errorf("server nearCapOf = %v %v, want 78 true", used, ok)
			}
			srv.turnSpend.m = map[string]turnSpend{near.who(): {used: 78, per: 5, learned: true}}
			if h := srv.nearCapHeld(&near, now); h == nil || h.cap != 80 {
				t.Errorf("next turn crosses 80%%: %+v, want held", h)
			}
			if !ptrTo(cand("pooled", model)).pooled(now) {
				t.Error("spent scoped week with room in five hours was not pooled")
			}
			if got := spendsOn(&spent); got != "Week" {
				t.Errorf("spendsOn = %q, want Week", got)
			}
			if !ptrTo(cand("credits", model)).pastWindows(now) {
				t.Error("account past its week was not spending credits")
			}
		})
	}
	for _, model := range []string{"my-free", "openrouter-free"} {
		if got := ptrTo(cand("paid", model)).full(now); !got.IsZero() {
			t.Errorf("excluded %s held until %v", model, got)
		}
		// an allowance whose every window excludes model (notModels) says
		// nothing of what model has left: never Known=true, Used=0 (chen
		// on Discord: WorkBuddy AI's deepseek-v4.1-flash showed 100% left)
		paid := cand("paid", model)
		_, wg := weigh(p, []candidate{paid}, model, provider.Chat)
		if w := weighed(paid, p, wg, false, provider.Chat); w.Known {
			t.Errorf("excluded %s traced as known=%v used=%v, want known=false", model, w.Known, w.Used)
		}
		// nor does the account's usage cap hold it (ApocalypseYun on X)
		capped := p
		capped.AccountCaps = map[string]int{"paid": 80}
		if h := capHeld(&capped, &paid.p, model, now); h != nil {
			t.Errorf("the cap holds excluded %s: %+v", model, h)
		}
		if h := capHeld(&capped, &paid.p, "claude-opus-5.5", now); h == nil {
			t.Error("the cap no longer holds a paid model")
		}
	}
	// a paid model covered by the same notModels window stays Known with its used share
	paidOther := cand("paid", "claude-opus-5.5")
	_, wgPaid := weigh(p, []candidate{paidOther}, "claude-opus-5.5", provider.Chat)
	if w := weighed(paidOther, p, wgPaid, false, provider.Chat); !w.Known || w.Used != 100 {
		t.Errorf("paid model traced as known=%v used=%v, want true 100", w.Known, w.Used)
	}
	spent := cand("spent", "openrouter-mini")
	if h := capHeld(&provider.Provider{ID: "relay", AccountCaps: map[string]int{"spent": 80}}, &spent.p, "openrouter-mini", now); h != nil {
		t.Errorf("model outside the week's scope held: %+v", h)
	}
	reads := standInReads(t)
	reads.set("near", now.Add(-time.Minute), false)
	careful := cand("near", "claude-opus-5.5").p
	careful.CapCareful = true
	careful.AccountCaps = map[string]int{"near": 80}
	if h := capHeld(&careful, &careful, "claude-opus-5.5", now); h == nil || h.unread == "" || h.used != 78 {
		t.Errorf("careful near-cap account = %+v, want unread at 78%%", h)
	}
	readCareful(t.Context(), []provider.Provider{careful}, []string{"claude-opus-5.5"})
	if got := reads.askedFor(); len(got) != 1 || got[0] != "near" {
		t.Errorf("careful usage refreshed for %v, want near", got)
	}
	oldKey := keyAllowance
	t.Cleanup(func() { keyAllowance = oldKey })
	keyAllowance = func(provider.Provider) (provider.Allowance, bool) {
		return allowance(window("100", `"models":["my-model"]`)), true
	}
	key := candidate{p: provider.Provider{ID: "keys", Key: "k1"}, model: "my-model", rest: "keys"}
	if got := key.full(now); got.IsZero() {
		t.Error("key quota group no longer counts its listed model id")
	}
}
