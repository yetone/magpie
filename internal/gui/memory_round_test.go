package gui

import (
	"context"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/memdistill"
	"github.com/yetone/magpie/internal/provider"
)

// twoSpenders is a gateway whose group G has the same model at two
// providers, each spending any reply limit on reasoning at a level and
// answering with none, as deepseek-v4.1-flash did for JJasonSun (#11807).
func twoSpenders(t *testing.T) (a, b *ownAskUp) {
	t.Helper()
	catalog.Reset()
	t.Cleanup(catalog.Reset)
	a, b = &ownAskUp{}, &ownAskUp{}
	for id, u := range map[string]*ownAskUp{"campus": a, "paid": b} {
		up := u.server(t, func(_ string, body map[string]any) string {
			if e, _ := body["reasoning_effort"].(string); e != "" && e != "none" {
				return glmCutChat(int64(body["max_tokens"].(float64)))
			}
			return chatReply(`{"merge":[]}`, "stop")
		})
		if err := provider.Save(provider.Provider{ID: id, Name: id, Key: "k", Models: []string{"glm-5.4"}, Chat: up.URL + "/v1"}); err != nil {
			t.Fatal(err)
		}
		if err := catalog.SaveLive(id, up.URL+"/v1", []catalog.Model{{ID: "glm-5.4", Reasoning: true, Efforts: glmLevels}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"campus/glm-5.4", "paid/glm-5.4"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	prev := served.Swap(gateway.New())
	t.Cleanup(func() { served.Store(prev) })
	return a, b
}

func levelsAsked(u *ownAskUp) []any {
	_, bodies := u.take()
	out := []any{}
	for _, b := range bodies {
		out = append(out, b["reasoning_effort"])
	}
	return out
}

// A reply cut at the level picked for memory is asked again with thinking
// off, and nobody else is asked it at that level first: the paid member of
// the group spent a whole reply limit on it too (JJasonSun, #11807).
func TestSideCallCutAsksNoOtherMember(t *testing.T) {
	sandboxHome(t)
	campus, paid := twoSpenders(t)
	got, err := completeVia(served.Load(), context.Background(), "group/g", "high", "s", "u")
	if err != nil || got != `{"merge":[]}` {
		t.Fatalf("%q %v", got, err)
	}
	if a, b := levelsAsked(campus), levelsAsked(paid); len(a) != 2 || a[0] != "high" || a[1] == "high" || len(b) != 0 {
		t.Errorf("the first member was asked at %v, the paid one at %v", a, b)
	}
}

// The later requests of one reading or tidy begin with thinking off once one
// was cut at the picked level and answered so; the next reading begins at
// the picked level again (#11807).
func TestSideCallRoundStaysLowered(t *testing.T) {
	sandboxHome(t)
	campus, paid := twoSpenders(t)
	round := memdistill.WithRound(context.Background())
	for range 3 {
		if got, err := completeVia(served.Load(), round, "group/g", "high", "s", "u"); err != nil || got != `{"merge":[]}` {
			t.Fatalf("%q %v", got, err)
		}
	}
	a, b := levelsAsked(campus), levelsAsked(paid)
	high := 0
	for _, e := range a {
		if e == "high" {
			high++
		}
	}
	if len(a) != 4 || high != 1 || a[0] != "high" || len(b) != 0 {
		t.Errorf("one round's three requests were asked at %v, the paid member at %v", a, b)
	}
	if _, err := completeVia(served.Load(), memdistill.WithRound(context.Background()), "group/g", "high", "s", "u"); err != nil {
		t.Fatal(err)
	}
	if a := levelsAsked(campus); len(a) != 2 || a[0] != "high" {
		t.Errorf("the next round was asked at %v", a)
	}
}
