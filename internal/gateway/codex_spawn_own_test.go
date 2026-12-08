package gateway

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// Spawn choices follow the own-model switch, including settings saved before
// ownModelsShown existed, while keeping the configured and served models (#8969)
func TestSpawnChoicesOwnModelsHidden(t *testing.T) {
	for _, tc := range []struct {
		name       string
		provider   provider.Provider
		now        string
		hidden     []string
		picked     []string
		wantShown  []string
		wantHidden []string
		wantRouted []string
	}{
		{
			name:       "native only",
			provider:   provider.Provider{ID: "codex", Off: true},
			wantShown:  []string{"gpt-6-sol", "gpt-5.5", "fake/m1"},
			wantHidden: []string{"fake/m1"},
			wantRouted: []string{"fake/m1"},
		},
		{
			name:       "configured native model stays",
			provider:   provider.Provider{ID: "codex", Off: true},
			now:        "gpt-5.5",
			wantShown:  []string{"gpt-6-sol", "gpt-5.5", "fake/m1"},
			wantHidden: []string{"gpt-5.5", "fake/m1"},
			wantRouted: []string{"fake/m1"},
		},
		{
			name:       "served model stays and provider picks narrow",
			provider:   provider.Provider{ID: "codex", Models: []string{"gpt-6-sol"}},
			wantShown:  []string{"gpt-6-sol", "fake/m1"},
			wantHidden: []string{"gpt-6-sol", "fake/m1"},
			wantRouted: []string{"codex/gpt-6-sol", "fake/m1"},
		},
		{
			name:       "native hidden also hides configured model",
			provider:   provider.Provider{ID: "codex"},
			now:        "gpt-6-sol",
			hidden:     []string{"codex/gpt-6-sol"},
			wantShown:  []string{"gpt-5.5", "fake/m1"},
			wantHidden: []string{"gpt-5.5", "fake/m1"},
			wantRouted: []string{"codex/gpt-5.5", "fake/m1"},
		},
		{
			name:       "agent picks still narrow native models",
			provider:   provider.Provider{ID: "codex"},
			picked:     []string{"codex/gpt-5.5", "fake/m1"},
			wantShown:  []string{"gpt-5.5", "fake/m1"},
			wantHidden: []string{"gpt-5.5", "fake/m1"},
			wantRouted: []string{"codex/gpt-5.5", "fake/m1"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			codexSignedIn(t)
			cache := filepath.Join(os.Getenv("HOME"), ".codex", "models_cache.json")
			if err := os.WriteFile(cache, []byte(`{"models":[{"slug":"gpt-6-sol","visibility":"list","priority":1},{"slug":"gpt-5.5","visibility":"list","priority":2},{"slug":"codex-auto-review","visibility":"hide","priority":3}]}`), 0o600); err != nil {
				t.Fatal(err)
			}
			for _, p := range []provider.Provider{tc.provider, {ID: "fake", Name: "Fake", Key: "k", Models: []string{"m1"}, Chat: "https://fake.invalid/v1"}} {
				if err := provider.Save(p); err != nil {
					t.Fatal(err)
				}
			}
			wasNow := CodexModelNow
			CodexModelNow = func() string { return tc.now }
			t.Cleanup(func() { CodexModelNow = wasNow })
			if err := provider.SetHiddenModels("codex", tc.hidden); err != nil {
				t.Fatal(err)
			}
			if tc.picked != nil {
				if err := provider.SetOnlyPicked("codex", true); err != nil {
					t.Fatal(err)
				}
				if err := provider.SetPickedModels("codex", tc.picked); err != nil {
					t.Fatal(err)
				}
			}
			s := settings.Load()
			s.OwnModelsHidden = []string{"codex"}
			s.OwnModelsShown = nil
			if err := settings.Save(s); err != nil {
				t.Fatal(err)
			}
			for _, step := range []struct {
				name string
				own  *bool
				want []string
			}{
				{"saved hidden setting", nil, tc.wantHidden},
				{"switched on", new(false), tc.wantShown},
				{"switched off", new(true), tc.wantHidden},
				{"switched back on", new(false), tc.wantShown},
			} {
				t.Run(step.name, func(t *testing.T) {
					if step.own != nil {
						if err := provider.SetOwnModelsHidden("codex", *step.own); err != nil {
							t.Fatal(err)
						}
					}
					for _, path := range []struct {
						native bool
						want   []string
					}{{true, step.want}, {false, tc.wantRouted}} {
						req := httptest.NewRequest("POST", CodexPath+"/responses", nil)
						var got []string
						for _, c := range spawnChoices(req, "fake/m1", path.native) {
							got = append(got, c.slug)
						}
						want := slices.Clone(path.want)
						slices.Sort(got)
						slices.Sort(want)
						if !slices.Equal(got, want) {
							t.Errorf("spawn_agent choices (native %v) = %v, want %v", path.native, got, want)
						}
					}
				})
			}
		})
	}
}
