package catalog

import "testing"

// A dotted version and a window mark can name the same priced model
// together (#6725), as well as each on its own.
func TestPricedByDottedWindow(t *testing.T) {
	writeCatalog(t, `{"anthropic":{"models":{
		"claude-fable-5-2":{"id":"claude-fable-5-2","cost":{"input":8,"output":40}}}}}`)
	for _, id := range []string{
		"claude-fable-5.2[1m]",
		"anthropic/Claude-Fable-5.2[1M]",
		"claude-fable-5.2[200k]",
		"claude-fable-5.2[1.5m]",
		"claude-fable-5-2[1m]",
		"claude-fable-5.2",
	} {
		if pr, ok := PricedBy([]string{"anthropic"}, id); !ok || pr.Input != 8 || pr.Output != 40 {
			t.Errorf("PricedBy(%q) = %+v, %v, want 8/40", id, pr, ok)
		}
	}
	for _, id := range []string{"claude-fable-5.2[fast]", "claude-fable-5.2[0m]", "claude-fable-9.2[1m]"} {
		if pr, ok := PricedBy([]string{"anthropic"}, id); ok {
			t.Errorf("PricedBy(%q) = %+v, want no price", id, pr)
		}
	}
}

// Distinct prices in this fixture tell a listed window's own price apart
// from its base model's, and keep provider order at the same lookup step.
func TestPricedByDottedWindowKeepsListedPrices(t *testing.T) {
	writeCatalog(t, `{
		"anthropic":{"models":{
			"claude-fable-5-2":{"id":"claude-fable-5-2","cost":{"input":8}},
			"claude-fable-5-3":{"id":"claude-fable-5-3","cost":{"input":8}}}},
		"relay":{"models":{"claude-fable-5-3":{"id":"claude-fable-5-3","cost":{"input":9}}}},
		"dotted-base":{"models":{"claude-fable-5.3":{"id":"claude-fable-5.3","cost":{"input":10}}}},
		"window":{"models":{"claude-fable-5-2[1m]":{"id":"claude-fable-5-2[1m]","cost":{"input":12}}}},
		"dotted":{"models":{"claude-fable-5.2[1m]":{"id":"claude-fable-5.2[1m]","cost":{"input":18}}}}
	}`)
	for _, tc := range []struct {
		providers []string
		id        string
		want      float64
	}{
		{[]string{"relay", "anthropic"}, "claude-fable-5.3[1m]", 9},
		{[]string{"anthropic", "relay"}, "claude-fable-5.3[1m]", 8},
		{[]string{"anthropic", "window"}, "claude-fable-5.2[1m]", 12},
		{[]string{"anthropic", "window"}, "claude-fable-5-2[1m]", 12},
		{[]string{"window", "dotted"}, "claude-fable-5.2[1m]", 18},
		{[]string{"anthropic", "dotted"}, "relay/Claude-Fable-5.2[1M]", 18},
		{[]string{"anthropic", "dotted-base"}, "claude-fable-5.3[200k]", 10},
	} {
		if pr, ok := PricedBy(tc.providers, tc.id); !ok || pr.Input != tc.want {
			t.Errorf("PricedBy(%v, %q) = %+v, %v, want %v", tc.providers, tc.id, pr, ok, tc.want)
		}
	}
}

// A canonical entry for the full window id is still asked before the
// unmarked model, just as a listed full id is.
func TestPricedByDottedWindowKeepsCanonicalPrice(t *testing.T) {
	writeCatalog(t, `{"anthropic":{"models":{
		"claude-fable-5-2":{"id":"claude-fable-5-2","cost":{"input":8}},
		"claude-long-5-2":{"id":"claude-long-5-2","canonical_model_id":"anthropic/claude-fable-5.2[1m]","cost":{"input":14}}
	}}}`)
	if pr, ok := PricedBy([]string{"anthropic"}, "claude-fable-5.2[1m]"); !ok || pr.Input != 14 {
		t.Errorf("PricedBy = %+v, %v, want the full canonical id's 14", pr, ok)
	}
}

// A listed window variant without a price is not the base model, even
// when only the base model has a price.
func TestPricedByDottedWindowLeavesUnpricedVariants(t *testing.T) {
	writeCatalog(t, `{"anthropic":{"models":{
		"claude-fable-5-2":{"id":"claude-fable-5-2","cost":{"input":8}},
		"claude-fable-5.2[1m]":{"id":"claude-fable-5.2[1m]"}
	}}}`)
	if pr, ok := PricedBy([]string{"anthropic"}, "claude-fable-5.2[1m]"); ok {
		t.Errorf("PricedBy = %+v, want the listed variant to stay unpriced", pr)
	}
}
