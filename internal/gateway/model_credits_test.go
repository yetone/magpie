package gateway

import (
	"net/http/httptest"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// A model's row of /v1/models carries the credits it spends of its
// subscription as magpie's own picker shows them (#8433): rate, the rate
// before a discount, free. A model with none stated carries none of the
// three, and the lists of one client's own shape (Claude Desktop's,
// Science's, built on modelObject alone) stay as they were.
func TestModelListSubscriptionCredits(t *testing.T) {
	for _, tc := range []struct {
		name    string
		rate    float64
		was     float64
		free    bool
		present bool
	}{
		{"discount", 0.03, 0.29, false, true},
		{"regular", 1, 0, false, true},
		{"free", 0, 0, true, true},
		{"unknown", 0, 0, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := provider.Entry{ID: "vendor/model", Provider: &provider.Provider{ID: "vendor"}, Rate: tc.rate, RateWas: tc.was, Free: tc.free}
			for list, row := range map[string]map[string]any{
				"the list":       (modelRows{}).row(e, "Model"),
				"a model's page": pricedModelObject(httptest.NewRequest("GET", "/v1/models/vendor/model", nil), e),
			} {
				for key, want := range map[string]any{"rate": tc.rate, "rateWas": tc.was, "free": tc.free} {
					if got, ok := row[key]; ok != tc.present || ok && got != want {
						t.Errorf("%s: %s = %v, present %v; want %v, present %v", list, key, got, ok, want, tc.present)
					}
				}
			}
			for _, key := range []string{"rate", "rateWas", "free"} {
				if _, ok := modelObject(e)[key]; ok {
					t.Errorf("modelObject has %s: Claude Desktop's and Science's lists would change", key)
				}
			}
		})
	}
}
