package gateway

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// unitV2 is models.dev's v2 prices of media models: two of each kind priced
// by the same thing, one priced by another, and one listed at 0, which is
// how it lists many it has no price for.
const unitV2 = `{"maker": {"id": "maker", "name": "Maker", "models": {
  "draw-hd": {"id": "draw-hd", "type": "image", "canonical_id": "maker/draw-hd", "cost": {"image": {"output": {"price": 0.04, "unit": "image"}}}},
  "draw-lite": {"id": "draw-lite", "type": "image", "canonical_id": "maker/draw-lite", "cost": {"text": {"input": {"price": 5}}, "image": {"output": {"price": 0.02, "unit": "image"}}}},
  "draw-mp": {"id": "draw-mp", "type": "image", "canonical_id": "maker/draw-mp", "cost": {"image": {"output": {"price": 0.003, "unit": "megapixel"}}}},
  "draw-token": {"id": "draw-token", "type": "image", "canonical_id": "maker/draw-token", "cost": {"text": {"input": {"price": 5}}, "image": {"output": {"price": 40}}}},
  "draw-zero": {"id": "draw-zero", "type": "image", "canonical_id": "maker/draw-zero", "cost": {"image": {"output": {"price": 0, "unit": "image"}}}},
  "film-hd": {"id": "film-hd", "type": "video", "canonical_id": "maker/film-hd", "cost": {"video": {"output": {"price": 0.1, "unit": "second"}}}},
  "film-lite": {"id": "film-lite", "type": "video", "canonical_id": "maker/film-lite", "cost": {"video": {"output": {"price": 0.05, "unit": "second"}}}},
  "say-hd": {"id": "say-hd", "type": "speech", "canonical_id": "maker/say-hd", "cost": {"text": {"input": {"price": 30, "unit": "character"}}}},
  "say-lite": {"id": "say-lite", "type": "speech", "canonical_id": "maker/say-lite", "cost": {"text": {"input": {"price": 15, "unit": "character"}}}},
  "hear-hd": {"id": "hear-hd", "type": "transcription", "canonical_id": "maker/hear-hd", "cost": {"audio": {"input": {"price": 0.0006667, "unit": "minute"}}}},
  "hear-lite": {"id": "hear-lite", "type": "transcription", "canonical_id": "maker/hear-lite", "cost": {"audio": {"input": {"price": 0.00063, "unit": "minute"}}}}
}}}`

// unitPrices serves mediaVendors' x and y with unitV2's models beside
// draw-none, which nothing prices.
func unitPrices(t *testing.T, edit func(p *provider.Provider)) {
	t.Helper()
	mediaVendors(t, false)
	ms := []catalog.Model{{ID: "chat"}, {ID: "embed-1", Serves: catalog.ServesEmbedding}, {ID: "embed-2", Serves: catalog.ServesEmbedding}}
	for _, id := range []string{"draw-hd", "draw-lite", "draw-mp", "draw-token", "draw-zero", "draw-none"} {
		ms = append(ms, catalog.Model{ID: id, Draws: true})
	}
	for _, id := range []string{"film-hd", "film-lite"} {
		ms = append(ms, catalog.Model{ID: id, Films: true})
	}
	for _, id := range []string{"say-hd", "say-lite"} {
		ms = append(ms, catalog.Model{ID: id, Serves: catalog.ServesSpeech})
	}
	for _, id := range []string{"hear-hd", "hear-lite"} {
		ms = append(ms, catalog.Model{ID: id, Serves: catalog.ServesTranscription})
	}
	for _, id := range []string{"x", "y"} {
		p, err := provider.Find(id)
		if err != nil {
			t.Fatal(err)
		}
		if err := catalog.SaveLive(id, p.Chat, ms); err != nil {
			t.Fatal(err)
		}
		if edit != nil {
			edit(p)
			if err := provider.Save(*p); err != nil {
				t.Fatal(err)
			}
		}
	}
	os.MkdirAll(filepath.Dir(catalog.V2Path()), 0o755)
	if err := os.WriteFile(catalog.V2Path(), []byte(unitV2), 0o644); err != nil {
		t.Fatal(err)
	}
	catalog.Reset()
	t.Cleanup(catalog.Reset)
}

// orderAmong is the order a request to a group of members goes in, by
// provider, as the group's media requests are planned, and the preview's
// plan, which has them in the same order.
func orderAmong(t *testing.T, routing string, members ...string) (string, GroupPlan) {
	t.Helper()
	if err := provider.SaveGroup(provider.Group{ID: "g", Name: "g", Members: members, Routing: routing}); err != nil {
		t.Fatal(err)
	}
	// FindGroup leaves out what no chat goes to; a media request keeps it
	g, ms, ok := provider.FindGroupAlso("group/g", func(provider.Provider, string) bool { return true })
	if !ok || len(ms) != len(members) {
		t.Fatalf("the group's members are %+v", ms)
	}
	cs, _ := New().planMediaGroup(g, ms)
	var order, shown strings.Builder
	for _, c := range cs {
		order.WriteString(c.p.ID + "/" + c.model + " ")
	}
	plan, by := PlanGroup(g), ""
	for _, r := range plan.Rows {
		shown.WriteString(r.Provider + "/" + r.Model + " ")
		by += r.Provider
	}
	if order.String() != shown.String() {
		t.Errorf("%v under %s: a request goes %s, the preview says %s", members, routing, order.String(), shown.String())
	}
	return by, plan
}

// modelsAmong is orderAmong by model, the drawers' names without "draw-".
func modelsAmong(t *testing.T, routing string, members ...string) string {
	t.Helper()
	_, plan := orderAmong(t, routing, members...)
	var ms []string
	for _, r := range plan.Rows {
		ms = append(ms, strings.TrimPrefix(r.Model, "draw-"))
	}
	return strings.Join(ms, " ")
}

// renewFirst has the key of provider first renew before the other's.
func renewFirst(t *testing.T, first string) {
	t.Helper()
	now := time.Now()
	of := map[string]provider.Allowance{"key-x": week(10, now.Add(5*24*time.Hour)), "key-y": week(10, now.Add(5*24*time.Hour))}
	of["key-"+first] = week(10, now.Add(24*time.Hour))
	keyWindows(t, of)
}

// One with no known price goes last, as in a group of chat models, and the
// others are ranked by their price: it kept them all in the listed order.
func TestAMediaPriceNotKnownGoesLast(t *testing.T) {
	unitPrices(t, nil)
	renewFirst(t, "x") // the price goes before the renewal
	for _, routing := range []string{provider.Cheapest, provider.FreeCheapest} {
		if got := modelsAmong(t, routing, "x/draw-none", "x/draw-hd", "y/draw-lite"); got != "lite hd none" {
			t.Errorf("%s: %s, want the lowest price first and the one not known last", routing, got)
		}
	}
}

// Several with no known price are last in the listed order, or by which
// one's quota renews soonest under Free, then cheapest.
func TestMediaPricesNotKnownAmongThemselves(t *testing.T) {
	unitPrices(t, nil)
	renewFirst(t, "y")
	for routing, want := range map[string]string{provider.Cheapest: "lite none zero", provider.FreeCheapest: "lite zero none"} {
		if got := modelsAmong(t, routing, "x/draw-none", "y/draw-zero", "y/draw-lite"); got != want {
			t.Errorf("%s: %s, want %s", routing, got, want)
		}
	}
}

// Prices of different units rank nothing: the listed order, or the soonest
// renewal, before the one with no known price all the same.
func TestMediaOfDifferentUnitsBeforeAPriceNotKnown(t *testing.T) {
	unitPrices(t, nil)
	renewFirst(t, "x")
	for _, c := range []struct {
		routing, want string
		members       []string
	}{
		{provider.Cheapest, "hd mp none", []string{"x/draw-none", "x/draw-hd", "y/draw-mp"}},
		{provider.Cheapest, "mp hd none", []string{"x/draw-none", "y/draw-mp", "x/draw-hd"}},
		{provider.FreeCheapest, "hd mp none", []string{"x/draw-none", "y/draw-mp", "x/draw-hd"}},
	} {
		if got := modelsAmong(t, c.routing, c.members...); got != c.want {
			t.Errorf("%v under %s: %s, want %s", c.members, c.routing, got, c.want)
		}
	}
}

// Cheapest first ranks images, videos, speech and transcriptions by what
// their vendors bill them for, when each member is billed for the same
// thing; it ranked them by the price of their tokens, which these have
// none of, so each was last alike (cheez_ai on X). Billed for different
// things they keep the list's order, and one with no price goes last.
func TestCheapestFirstRanksMediaByTheirUnit(t *testing.T) {
	unitPrices(t, nil)
	for _, c := range []struct {
		what, x, y, want string
	}{
		{"images by the image", "draw-hd", "draw-lite", "yx"},
		{"images by the image, cheapest listed first", "draw-lite", "draw-hd", "xy"},
		{"videos by the second", "film-hd", "film-lite", "yx"},
		{"speech by the character", "say-hd", "say-lite", "yx"},
		{"transcriptions a hair apart by the minute", "hear-hd", "hear-lite", "yx"},
		{"an image and a megapixel", "draw-hd", "draw-mp", "xy"},
		{"an image and a million tokens", "draw-token", "draw-hd", "xy"},
		{"the first with no price", "draw-none", "draw-lite", "yx"},
		{"the second with no price", "draw-hd", "draw-none", "xy"},
		{"the first at a catalog's 0", "draw-zero", "draw-hd", "yx"},
		{"the second at a catalog's 0", "draw-hd", "draw-zero", "xy"},
	} {
		for _, routing := range []string{provider.Cheapest, provider.FreeCheapest} {
			if got, _ := orderAmong(t, routing, "x/"+c.x, "y/"+c.y); got != c.want {
				t.Errorf("%s under %s: %s, want %s", c.what, routing, got, c.want)
			}
		}
	}
	// the preview says each one's price and of what, ranked or not
	_, plan := orderAmong(t, provider.Cheapest, "x/draw-hd", "y/draw-mp")
	if len(plan.Rows) != 2 || plan.Rows[0].Price == nil || plan.Rows[1].Price == nil ||
		*plan.Rows[0].Price != (SeatPrice{Unit: "image", Each: 0.04}) || *plan.Rows[1].Price != (SeatPrice{Unit: "megapixel", Each: 0.003}) {
		t.Errorf("an image and a megapixel are previewed as %+v", plan.Rows)
	}
	_, plan = orderAmong(t, provider.Cheapest, "x/hear-hd", "y/hear-lite")
	if p := plan.Rows[0].Price; p == nil || p.Unit != "minute" || math.Abs(p.Each-0.00063) > 1e-9 {
		t.Errorf("a transcription's price is %+v, want 0.00063 a minute", p)
	}
	_, plan = orderAmong(t, provider.Cheapest, "x/draw-token", "y/draw-zero")
	if p := plan.Rows[0].Price; p == nil || *p != (SeatPrice{Unit: "token", Each: 40}) {
		t.Errorf("a price by the image's tokens is %+v", p)
	}
	if p := plan.Rows[1].Price; p != nil {
		t.Errorf("a catalog's 0 is told as a price: %+v", p)
	}
}

// The rate a provider bills at counts, as in Usage: one model on two is
// cheaper where it is billed at half.
func TestCheapestFirstCountsAMediaRate(t *testing.T) {
	unitPrices(t, func(p *provider.Provider) {
		if p.ID == "y" {
			p.PriceRate = 0.5
		}
	})
	got, plan := orderAmong(t, provider.Cheapest, "x/draw-hd", "y/draw-hd")
	if got != "yx" || plan.Rows[0].Price == nil || math.Abs(plan.Rows[0].Price.Each-0.02) > 1e-9 {
		t.Errorf("%s with %+v, want y first at $0.02 an image", got, plan.Rows)
	}
}

// Free is only what the provider or the user says is: models.dev's 0 for
// one of these is as often a price it lacks, and put it first.
func TestFreeFirstTakesNoCatalogZeroForMedia(t *testing.T) {
	// models.dev's older list has it at 0 a token too, in the catalog the
	// provider names, which makes a chat model free (FreeModel)
	unitPrices(t, func(p *provider.Provider) { p.Catalog = "maker" })
	if err := os.WriteFile(catalog.CachePath(), []byte(`{"maker":{"id":"maker","name":"Maker","models":{
		"draw-zero":{"id":"draw-zero","name":"Draw Zero","modalities":{"input":["text"],"output":["image"]},"cost":{"input":0,"output":0}}}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	catalog.Reset()
	if p, err := provider.Find("y"); err != nil || !p.FreeModel("draw-zero") {
		t.Fatalf("the catalog's 0 makes no model free (%v): nothing is proved here", err)
	}
	routings := []string{provider.FreeFirst, provider.FreeCheapest, provider.FreeExpiring, provider.Cheapest}
	for _, routing := range routings {
		if got, plan := orderAmong(t, routing, "x/draw-hd", "y/draw-zero"); got != "xy" || plan.Rows[1].Free {
			t.Errorf("%s: %s, want x first and y not free: %+v", routing, got, plan.Rows)
		}
	}
	// every model of y counted free: first, whatever the others are billed for
	unitPrices(t, func(p *provider.Provider) { p.CountFree = p.ID == "y" })
	for _, routing := range routings {
		got, plan := orderAmong(t, routing, "x/draw-hd", "y/draw-mp")
		if got != "yx" {
			t.Errorf("%s: %s, want the free one first", routing, got)
			continue
		}
		if routing == provider.Cheapest && (plan.Rows[0].Price == nil || !plan.Rows[0].Price.Free) {
			t.Errorf("the free one's price is %+v", plan.Rows[0].Price)
		}
	}
	// or priced at nothing by the user
	unitPrices(t, nil)
	nothing := 0.0
	if err := settings.Save(settings.Settings{ModelPrices: map[string]settings.ModelPrice{
		"y/*": {Input: &nothing, Output: &nothing, CacheRead: &nothing, CacheWrite: &nothing}}}); err != nil {
		t.Fatal(err)
	}
	for _, routing := range routings {
		if got, _ := orderAmong(t, routing, "x/draw-hd", "y/draw-zero"); got != "yx" {
			t.Errorf("%s: %s, want the one the user priced at nothing first", routing, got)
		}
	}
}

// Embeddings are billed by the token, so they are ranked as chats are, but
// one with no price goes last.
func TestCheapestFirstRanksEmbeddingsByTheToken(t *testing.T) {
	unitPrices(t, nil)
	dear, cheap, nothing := 0.13, 0.02, 0.0
	set := settings.Settings{ModelPrices: map[string]settings.ModelPrice{
		"x/embed-1": {Input: &dear, Output: &nothing, CacheRead: &nothing, CacheWrite: &nothing},
		"y/embed-1": {Input: &cheap, Output: &nothing, CacheRead: &nothing, CacheWrite: &nothing},
	}}
	if err := settings.Save(set); err != nil {
		t.Fatal(err)
	}
	got, plan := orderAmong(t, provider.Cheapest, "x/embed-1", "y/embed-1")
	if got != "yx" || plan.Rows[0].Price == nil || *plan.Rows[0].Price != (SeatPrice{Input: 0.02}) {
		t.Errorf("%s with %+v, want y first at $0.02 a million tokens in", got, plan.Rows)
	}
	if got, _ := orderAmong(t, provider.Cheapest, "x/embed-2", "y/embed-1"); got != "yx" {
		t.Errorf("%s, want the one with no price last", got)
	}
}
