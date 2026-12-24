package gui

// 33333 on Discord: a relay whose only pick left its list serves none, and
// /api/providers says which it waits for (picksAway). A Save of its editor
// that says nothing of it keeps waiting; one with an empty delisted, as
// Vendor's list clicked sends, gives it up. A provider of a preset goes
// through its own branch of the save.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

func TestProviderSavePicksAway(t *testing.T) {
	for _, preset := range []string{"", "deepseek"} {
		t.Run("preset "+preset, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			t.Setenv("USERPROFILE", os.Getenv("HOME"))
			t.Setenv("XDG_CONFIG_HOME", t.TempDir())
			t.Setenv("XDG_CACHE_HOME", t.TempDir())
			var mu sync.Mutex
			var list []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if !strings.HasSuffix(r.URL.Path, "/models") {
					http.NotFound(w, r)
					return
				}
				mu.Lock()
				defer mu.Unlock()
				data := []map[string]string{}
				for _, id := range list {
					data = append(data, map[string]string{"id": id, "object": "model"})
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"object": "list", "data": data})
			}))
			t.Cleanup(srv.Close)
			id := "relay"
			if preset != "" {
				id = preset
			}
			read := func(ids ...string) {
				t.Helper()
				mu.Lock()
				list = ids
				mu.Unlock()
				p, err := provider.Find(id)
				if err != nil {
					t.Fatal(err)
				}
				if _, _, err := p.Refetch(context.Background()); err != nil {
					t.Fatal(err)
				}
			}
			if err := provider.Save(provider.Provider{ID: id, Name: "Relay", Preset: preset, Key: "k", Chat: srv.URL + "/v1"}); err != nil {
				t.Fatal(err)
			}
			mux := http.NewServeMux()
			providerRoutes(mux, nil)
			save := func(more string) {
				t.Helper()
				w := httptest.NewRecorder()
				body := `{"id":"` + id + `","from":"` + id + `","name":"Relay","preset":"` + preset + `","chat":"` + srv.URL + `/v1",` + more + `}`
				mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/provider/save", strings.NewReader(body)))
				if w.Code != 200 {
					t.Fatalf("%d %s", w.Code, w.Body)
				}
			}
			row := func() (away, on []string) {
				t.Helper()
				w := httptest.NewRecorder()
				mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/providers", nil))
				var got struct {
					Providers []struct {
						ID        string   `json:"id"`
						PicksAway []string `json:"picksAway"`
						Models    []struct {
							ID string `json:"id"`
							On bool   `json:"on"`
						} `json:"models"`
					} `json:"providers"`
				}
				if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
					t.Fatal(err)
				}
				for _, p := range got.Providers {
					if p.ID != id {
						continue
					}
					for _, m := range p.Models {
						if m.On {
							on = append(on, m.ID)
						}
					}
					return p.PicksAway, on
				}
				t.Fatalf("no %s in the list", id)
				return nil, nil
			}
			want := func(when string, away, on []string) {
				t.Helper()
				if a, o := row(); !slices.Equal(a, away) || !slices.Equal(o, on) {
					t.Fatalf("%s: away %v, served %v, want %v and %v", when, a, o, away, on)
				}
			}
			read("glm-6.3", "glm-5.1")
			save(`"models":["glm-6.3"]`)
			want("picked", nil, []string{"glm-6.3"})
			read("qwen-4", "deepseek-v5")
			want("its pick not listed", []string{"glm-6.3"}, nil)
			save(`"models":[]`)
			want("another setting saved", []string{"glm-6.3"}, nil)
			read("glm-6.3", "glm-5.1", "qwen-4")
			want("listed again", nil, []string{"glm-6.3"})
			read("qwen-4", "deepseek-v5")
			save(`"models":[],"delisted":[]`)
			want("the vendor's list asked for", nil, []string{"qwen-4", "deepseek-v5"})
		})
	}
}
