package gateway

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// aaron0x10 on X: a group routed "free-cheap" spends the free quota lost
// soonest first, and once no free one has quota left the cheapest paid
// one, of two that cost the same the one whose quota is lost soonest.
// The prices are the user's own, read at the request's time; the trace
// tells the paid rows' prices and when their quota is lost.
func TestGroupSpendsFreeThenCheapest(t *testing.T) {
	fresh(t)
	old := allowances
	defer func() { allowances = old }()
	now := time.Now()
	share := map[string]provider.Allowance{}
	allowances = func(string) map[string]provider.Allowance { return share }
	window := func(used float64, resets time.Duration) provider.Allowance {
		return provider.Allowance{{Name: "Credits", Used: used, Resets: now.Add(resets), Span: 30 * 24 * time.Hour}}
	}
	share["wb"] = window(30, 3*24*time.Hour)
	share["mm"] = provider.Allowance{{Name: "Credits", Used: 20, RunsOut: now.Add(26 * time.Hour)}}
	share["late"] = window(10, 20*24*time.Hour)
	share["soon"] = window(10, 5*24*time.Hour)
	share["dear"] = window(10, 2*time.Hour) // renews soonest: Smart's first
	f := func(v float64) *float64 { return &v }
	if err := settings.Save(settings.Settings{ModelPrices: map[string]settings.ModelPrice{
		"plan-a/m": {Input: f(1), Output: f(2), CacheRead: f(0.1), CacheWrite: f(0)},
		"plan-b/m": {Input: f(1), Output: f(2), CacheRead: f(0.1), CacheWrite: f(0)},
		"plan-c/m": {Input: f(5), Output: f(10), CacheRead: f(0.5), CacheWrite: f(0)},
		"relay/m":  {Input: f(0.5), Output: f(1), CacheRead: f(0.05), CacheWrite: f(0)},
	}}); err != nil {
		t.Fatal(err)
	}
	acct := func(agent, user, plan string) candidate {
		return candidate{p: provider.Provider{ID: agent, Account: &provider.Account{Agent: agent, User: user, Plan: plan}}, model: "m", rest: agent + "#" + user}
	}
	key := candidate{p: provider.Provider{ID: "relay", Key: "sk-rl"}, model: "m", rest: "relay#k"}
	name := func(c candidate) string {
		if c.p.Account == nil {
			return c.p.ID
		}
		return c.p.Account.User
	}
	order := func(routing string) (string, []candidate, weighing) {
		g := provider.Provider{ID: provider.GroupPrefix + "mix", Routing: routing}
		cs := []candidate{acct("plan-c", "dear", "Pro"), acct("plan-a", "late", "Pro"), acct("workbuddy", "wb", "Free plan"),
			key, acct("plan-b", "soon", "Pro"), acct("minimax-code", "mm", "Free")}
		got, wg := weigh(g, cs, "m", provider.Chat)
		var s []string
		for _, c := range got {
			s = append(s, name(c))
		}
		return strings.Join(s, ","), got, wg
	}
	got, cs, wg := order(provider.FreeCheapest)
	if want := "mm,wb,relay,soon,late,dear"; got != want {
		t.Fatalf("free, then cheapest: %s, want %s", got, want)
	}
	g := provider.Provider{ID: provider.GroupPrefix + "mix", Routing: provider.FreeCheapest}
	b, _ := json.Marshal(weighed(cs[3], g, wg, false, provider.Chat))
	var row map[string]any
	_ = json.Unmarshal(b, &row)
	if row["free"] == true || row["expires"] == nil || row["price"] == nil {
		t.Errorf("the Routing page's row for the sooner of the two alike: %s", b)
	}
	// Free quota by expiry is as it was: the paid as Smart orders them
	if got, _, _ := order(provider.FreeExpiring); !strings.HasPrefix(got, "mm,wb,dear,") {
		t.Errorf("free quota by expiry: %s, want the paid as Smart orders them", got)
	}

	// every free one used up: the cheapest paid one first, the used up last
	share["mm"] = provider.Allowance{{Name: "Credits", Used: 100, RunsOut: now.Add(26 * time.Hour)}}
	share["wb"] = window(100, 24*time.Hour)
	if got, _, _ := order(provider.FreeCheapest); !strings.HasPrefix(got, "relay,soon,late,dear,") {
		t.Errorf("every free one used up: %s, want the paid by price first", got)
	}
}

// Free, then cheapest is a group's: a provider saved with it keeps Smart,
// and a group keeps it.
func TestFreeCheapestIsAGroupsOnly(t *testing.T) {
	fresh(t)
	if err := provider.Save(provider.Provider{ID: "rl", Name: "Relay", Key: "k", Chat: "https://relay.example/v1", Models: []string{"m"}, Routing: provider.FreeCheapest}); err != nil {
		t.Fatal(err)
	}
	if p, err := provider.Find("rl"); err != nil || p.Routing != "" {
		t.Fatalf("a provider kept routing free-cheap, want Smart: %v %+v", err, p)
	}
	if err := provider.SaveGroup(provider.Group{ID: "c", Name: "C", Members: []string{"rl/m"}, Routing: provider.FreeCheapest}); err != nil {
		t.Fatal(err)
	}
	if gs := provider.Groups(); len(gs) != 1 || gs[0].Routing != provider.FreeCheapest {
		t.Fatalf("the group didn't keep Free, then cheapest: %+v", gs)
	}
}
