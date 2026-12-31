package gateway

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// abilityEnv keeps a score table as the catalog's sync does. The numbers are
// Arena's of 2026-12-29: {overall, code, chat}.
func abilityEnv(t *testing.T) {
	t.Helper()
	resetDynamicTestState(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "local"))
	models := map[string]any{}
	add := func(name, by string, overall, code, chat int) {
		models[name] = map[string]any{"by": by, "overall": overall, "code": code, "chat": chat}
	}
	for i := range 100 {
		add(fmt.Sprintf("Filler %d", i), "text", 300, 300, 300)
	}
	add("Claude Fable 5.2", "", 1440, 1480, 1390)
	add("Claude Opus 5.6", "", 1400, 1445, 1360)
	add("GPT-6.3 Astra", "", 1385, 1427, 1340)
	add("Claude Opus 5.5", "", 1380, 1426, 1345)
	add("Claude Sonnet 5.6", "", 1343, 1384, 1295)
	add("GPT-6 Sol", "", 1180, 1203, 1155)
	add("Claude Haiku 5.5", "", 1110, 1156, 1057)
	add("Claude Haiku 4.5", "webdev", 809, 812, 774)
	add("GPT-4o", "text", 654, 501, 611)
	add("Chat Star", "text", 1390, 1390, 1390)
	add("Talker", "", 1050, 800, 1300)
	add("Coder", "", 1050, 1300, 800)
	b, err := json.Marshal(map[string]any{"published": "2026-12-29", "models": models})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(catalog.ScoresPath()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(catalog.ScoresPath(), b, 0o600); err != nil {
		t.Fatal(err)
	}
	price := func(out float64) settings.ModelPrice {
		in, zero := out/5, 0.0
		return settings.ModelPrice{Input: &in, Output: &out, CacheRead: &zero, CacheWrite: &zero}
	}
	if err := settings.Save(settings.Settings{ModelPrices: map[string]settings.ModelPrice{
		"p/claude-opus-5-5": price(25), "p/claude-sonnet-5-6": price(15), "p/gpt-6-sol": price(4),
		"p/claude-haiku-5-5": price(0.5), "p/claude-haiku-4-5": price(5), "p/gpt-4o-2024-11-20": price(10),
		"p/chat-star": price(1), "p/talker": price(3), "p/coder": price(3), "p/new-and-dear": price(25), "p/new-and-cheap": price(0.4),
	}}); err != nil {
		t.Fatal(err)
	}
	catalog.Reset()
	t.Cleanup(catalog.Reset)
}

func abilityUnit(t *testing.T, model string) dynamicUnit {
	t.Helper()
	now := time.Now()
	p := provider.Provider{ID: "p", Name: "P"}
	c := candidate{p: p, model: model, rest: "p"}
	pr := profileModel(&p, model, &provider.Entry{Model: model, Reasoning: true}, settings.Ref(), now)
	if pr.MakerOut == 0 {
		t.Fatalf("%s has no price", model)
	}
	return dynamicUnit{key: "p/" + model, label: "p/" + model, providerID: "p", head: c, profile: pr, awake: true, outPrice: pr.MakerOut}
}

func pickFor(t *testing.T, tier, goal, task string, difficulty float64, models ...string) (string, []DynamicCandidate) {
	t.Helper()
	var us []dynamicUnit
	for _, m := range models {
		us = append(us, abilityUnit(t, m))
	}
	order, scored := rankDynamicUnits(us, tier, "", goal, task, difficulty, "", 0, false, "", time.Now())
	return us[order[0]].head.model, scored
}

// A model's tier is what it can do, not what it costs; only one nobody has
// measured is guessed at from its price.
func TestDynamicTierByAbility(t *testing.T) {
	abilityEnv(t)
	for _, c := range []struct{ model, tier, priceTier string }{
		{"claude-opus-5-5", provider.DynamicTierFrontier, provider.DynamicTierFrontier},
		{"gpt-6-sol", provider.DynamicTierFrontier, provider.DynamicTierWorkhorse},
		{"claude-haiku-5-5", provider.DynamicTierWorkhorse, provider.DynamicTierFast},
		{"claude-haiku-4-5", provider.DynamicTierFast, provider.DynamicTierWorkhorse},
		{"gpt-4o-2024-11-20", provider.DynamicTierFast, provider.DynamicTierFrontier},
		{"chat-star", provider.DynamicTierWorkhorse, provider.DynamicTierFast}, // votes on chat alone
		{"new-and-dear", provider.DynamicTierFrontier, provider.DynamicTierFrontier},
		{"new-and-cheap", provider.DynamicTierFast, provider.DynamicTierFast},
	} {
		pr := abilityUnit(t, c.model).profile
		if pr.Tier != c.tier || pr.PriceTier != c.priceTier {
			t.Errorf("%s: tier %s, price %s (ability %.2f, $%.2f); want %s, %s", c.model, pr.Tier, pr.PriceTier, pr.Prior, pr.MakerOut, c.tier, c.priceTier)
		}
	}
}

func TestDynamicPicksByAbility(t *testing.T) {
	abilityEnv(t)
	pool := []string{"gpt-4o-2024-11-20", "claude-haiku-4-5", "claude-opus-5-5", "claude-haiku-5-5", "claude-sonnet-5-6"}
	for _, c := range []struct {
		name, tier, goal, task string
		difficulty             float64
		models                 []string
		want                   string
	}{
		{"an easy question goes to the cheap one", provider.DynamicTierFast, provider.DynamicGoalBalanced, dynTaskQA, 0.3, pool, "claude-haiku-5-5"},
		{"everyday code to the cheap one that is good enough", provider.DynamicTierWorkhorse, provider.DynamicGoalBalanced, dynTaskCoding, 1.3, pool, "claude-haiku-5-5"},
		{"hard work with quality first to the best", provider.DynamicTierFrontier, provider.DynamicGoalQuality, dynTaskArchitecture, 2.6, pool, "claude-opus-5-5"},
		{"hard work never to a dear old one", provider.DynamicTierFrontier, provider.DynamicGoalBalanced, dynTaskDebug, 2.6, []string{"gpt-4o-2024-11-20", "claude-sonnet-5-6"}, "claude-sonnet-5-6"},
		{"code to the one better at code", provider.DynamicTierWorkhorse, provider.DynamicGoalBalanced, dynTaskCoding, 1.3, []string{"talker", "coder"}, "coder"},
		{"a question to the one better at chat", provider.DynamicTierWorkhorse, provider.DynamicGoalBalanced, dynTaskQA, 1.3, []string{"coder", "talker"}, "talker"},
	} {
		if got, scored := pickFor(t, c.tier, c.goal, c.task, c.difficulty, c.models...); got != c.want {
			t.Errorf("%s: %s, want %s\n%+v", c.name, got, c.want, scored)
		}
	}
}

// A model just short of a tier is close behind one just in it: no cliff.
func TestDynamicFitHasNoCliff(t *testing.T) {
	at := func(v float64) dynamicProfile {
		a := catalog.ModelAbility{Overall: v, Code: v, Chat: v}
		return dynamicProfile{Measured: true, Ability: a, Prior: v, Tier: measuredTier(a), PriceTier: provider.DynamicTierFast}
	}
	for _, goal := range []string{provider.DynamicGoalBalanced, provider.DynamicGoalQuality, provider.DynamicGoalSaver, provider.DynamicGoalSpeed} {
		for _, tier := range []string{provider.DynamicTierFast, provider.DynamicTierWorkhorse, provider.DynamicTierFrontier} {
			last := fitScore(at(0), dynTaskCoding, tier, goal, 1)
			for i := 1; i <= 100; i++ {
				s := fitScore(at(float64(i)/100), dynTaskCoding, tier, goal, 1)
				if s < last || s-last > 0.05 {
					t.Fatalf("%s, %s: ability %.2f scores %.3f after %.3f", goal, tier, float64(i)/100, s, last)
				}
				last = s
			}
			if last < 0.99 {
				t.Errorf("%s, %s: the best scores %.3f", goal, tier, last)
			}
		}
	}
}
