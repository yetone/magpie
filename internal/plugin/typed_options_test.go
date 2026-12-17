package plugin

import (
	"context"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/settings"
)

// withtee on X: with WorkBuddy's "Free models only" saved on, the editor's
// Fetch models after turning it off in the form listed the free models
// alone until a Save. The user's fetch of a provider now lists by the
// options its form holds (WithTypedOptions), and saves none of them: the
// settings, the plugin's reads outside that listing, a listing magpie
// begins itself and another provider's fetch all go by the saved values.
func TestFetchListsByTypedOptions(t *testing.T) {
	sandbox(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	s := settings.Load()
	s.PluginOptions = map[string]map[string]bool{"optco": {"beta": false}}
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	abs, _ := filepath.Abs("testdata/options")
	if _, err := Add(ctx, abs); err != nil {
		t.Fatal(err)
	}
	lists := func(ps []Provider, err error) bool {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range ps {
			if p.ID == "optco" {
				return slices.ContainsFunc(p.Models, func(m Model) bool { return m.ID == "beta-model" })
			}
		}
		t.Fatal("optco isn't listed")
		return false
	}
	typed := WithTypedOptions(ctx, "optco", map[string]bool{"beta": true})
	if lists(ProvidersAsking(UserRefresh(ctx), "optco")) {
		t.Fatal("beta is saved off, yet a plain Fetch models listed beta-model")
	}
	if !lists(ProvidersAsking(UserRefresh(typed), "optco")) {
		t.Error("beta on in the form: Fetch models didn't list beta-model")
	}
	// saved nowhere: the settings, and the plugin's own read outside the
	// listing, are as they were
	if got := settings.Load().PluginOptions["optco"]; got["beta"] {
		t.Errorf("the settings say %v after the fetch", got)
	}
	if got, err := Validate(ctx, "optco", 0, "probe", ""); err != nil || got != `[{"auto-claim":true,"beta":false,"desktopPhotons":true,"long":false,"o0":false,"o1":false,"o2":false,"o3":false,"o4":false,"o5":false,"o6":false,"o7":false,"o8":false,"o9":false,"o10":false,"o11":false},false,false]` {
		t.Errorf("after the fetch the plugin read %s (%v)", got, err)
	}
	// only the user's fetch of that provider goes by them
	if lists(ProvidersAsking(typed)) {
		t.Error("a listing that is no user's refresh went by the form's values")
	}
	if lists(ProvidersAsking(UserRefresh(WithTypedOptions(ctx, "plain", map[string]bool{"beta": true})), "optco")) {
		t.Error("another provider's form values reached optco")
	}
	if lists(ProvidersAsking(UserRefresh(ctx), "optco")) {
		t.Error("the fetch after went by the form's values too")
	}
}
