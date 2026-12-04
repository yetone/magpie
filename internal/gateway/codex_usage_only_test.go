package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// Usage only keeps the ChatGPT account's visible models out of Codex's own
// list, as it does out of the general catalog (#2530): the hidden jobs and
// other providers' models stay. The list's ETag changes with it, so a
// running Codex asks again, and spawn_agent names none of them either.
// Codex's own models switched on in its model list bring them back under
// Usage only (xiunianhhh on X: the official models in Codex's menu, the
// account's usage read, nothing of it routed to other agents), and the
// switch reads on then; switched off again, they go.
func TestCodexUsageOnlyCatalog(t *testing.T) {
	codexSignedIn(t)
	// models_cache.json as Codex wrote it from the whole list before
	os.MkdirAll(filepath.Join(os.Getenv("HOME"), ".codex"), 0o700)
	os.WriteFile(filepath.Join(os.Getenv("HOME"), ".codex", "models_cache.json"), []byte(`{"etag":"\"v1\"","models":[{"slug":"gpt-6-sol","visibility":"list","priority":1},{"slug":"gpt-5.5","visibility":"list","priority":2},{"slug":"codex-auto-review","visibility":"hide","priority":3}]}`), 0o600)
	tags := map[string]string{}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"models":[{"slug":"gpt-6-sol","priority":1,"visibility":"list"},{"slug":"gpt-5.5","priority":2,"visibility":"list"},{"slug":"codex-auto-review","priority":3,"visibility":"hide"},{"slug":"gpt-reserve","priority":4,"visibility":"hide"}]}`)
	}))
	t.Cleanup(up.Close)
	was := provider.CodexBase
	provider.CodexBase = up.URL + "/backend-api/codex"
	t.Cleanup(func() { provider.CodexBase = was })
	if err := provider.Save(provider.Provider{ID: "fake", Name: "Fake", Key: "k", Models: []string{"m1"}, Chat: up.URL + "/v1"}); err != nil {
		t.Fatal(err)
	}
	gw := httptest.NewServer(New().Handler())
	t.Cleanup(gw.Close)
	for _, tc := range []struct {
		name string
		p    provider.Provider
		want []string
		// own: Codex's own models switched on (false) or off (true) in
		// its model list, as the user does; nil: never touched
		own *bool
	}{
		{"vendor list", provider.Provider{ID: "codex"}, []string{"gpt-6-sol", "gpt-5.5"}, nil},
		{"usage only", provider.Provider{ID: "codex", NoModels: true}, nil, nil},
		{"picked again", provider.Provider{ID: "codex", Models: []string{"gpt-6-sol"}}, []string{"gpt-6-sol"}, nil},
		{"off keeps native list", provider.Provider{ID: "codex", Off: true, NoModels: true}, []string{"gpt-6-sol", "gpt-5.5"}, nil},
		{"usage only, own switched on", provider.Provider{ID: "codex", NoModels: true}, []string{"gpt-6-sol", "gpt-5.5"}, new(false)},
		{"usage only, own switched off again", provider.Provider{ID: "codex", NoModels: true}, nil, new(true)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := provider.Save(tc.p); err != nil {
				t.Fatal(err)
			}
			if tc.own != nil {
				if err := provider.SetOwnModelsHidden("codex", *tc.own); err != nil {
					t.Fatal(err)
				}
			}
			s := settings.Load()
			if left := provider.OwnModelsLeftOut("codex"); left != (tc.want == nil) {
				t.Errorf("the switch reads Codex's own models left out %v, its list has %v (settings hidden %v shown %v)", left, tc.want, s.OwnModelsHidden, s.OwnModelsShown)
			}
			req, err := http.NewRequest(http.MethodGet, gw.URL+CodexPath+"/models?client_version=0.163.0", nil)
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Authorization", "Bearer chatgpt-token")
			res, err := gw.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			var list struct {
				Models []struct {
					Slug string `json:"slug"`
				} `json:"models"`
			}
			if err := json.NewDecoder(res.Body).Decode(&list); err != nil {
				t.Fatal(err)
			}
			if res.StatusCode != http.StatusOK {
				t.Fatalf("model list status %d", res.StatusCode)
			}
			var got []string
			for _, m := range list.Models {
				got = append(got, m.Slug)
			}
			want := append(slices.Clone(tc.want), "codex-auto-review", "gpt-reserve", "fake/m1")
			slices.Sort(got)
			slices.Sort(want)
			if !slices.Equal(got, want) {
				t.Fatalf("models = %v, want %v", got, want)
			}
			tags[tc.name] = res.Header.Get("ETag")
			var spawn []string
			for _, c := range spawnChoices(httptest.NewRequest("POST", CodexPath+"/responses", nil), "gpt-6-sol", true) {
				if c.slug == "gpt-6-sol" || c.slug == "gpt-5.5" {
					spawn = append(spawn, c.slug)
				}
			}
			if !slices.Equal(spawn, tc.want) {
				t.Errorf("spawn_agent offers the account's %v, want %v", spawn, tc.want)
			}
		})
	}
	if tags["usage only"] == tags["vendor list"] || tags["picked again"] == tags["usage only"] || tags["usage only, own switched on"] == tags["usage only"] {
		t.Errorf("ETag kept across Usage only: %q", tags)
	}
}
