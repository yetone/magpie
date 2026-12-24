package cli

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

// 33333 on Discord, the CLI's way: a relay whose only pick left its list
// serves none, and `provider models` says which it waits for; `models <id>
// all` and `set <id> models=` ask for its list and give the pick up.
func TestPicksAwayCmd(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("DSH_HOME", "")
	var mu sync.Mutex
	list := []string{"glm-6.3", "glm-5.1"}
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
	for _, c := range []struct {
		name string
		args []string
	}{
		{"models all", []string{"provider", "models", "relay", "all"}},
		{"set models=", []string{"provider", "set", "relay", "models="}},
	} {
		read := func(ids ...string) provider.Provider {
			t.Helper()
			mu.Lock()
			list = ids
			mu.Unlock()
			p, err := provider.Find("relay")
			if err != nil {
				t.Fatal(err)
			}
			if _, _, err := p.Refetch(context.Background()); err != nil {
				t.Fatal(err)
			}
			if p, err = provider.Find("relay"); err != nil {
				t.Fatal(err)
			}
			return *p
		}
		if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Key: "k", Chat: srv.URL + "/v1"}); err != nil {
			t.Fatal(err)
		}
		read("glm-6.3", "glm-5.1")
		if err := providerCmd([]string{"provider", "models", "relay", "glm-6.3"}); err != nil {
			t.Fatal(err)
		}
		p := read("qwen-4", "deepseek-v5")
		if got := p.Exposed(); len(got) != 0 {
			t.Fatalf("%s: serves %v without its pick", c.name, got)
		}
		if out, why := notExposed(p); !slices.Equal(out, []string{"qwen-4", "deepseek-v5"}) || why != "only glm-6.3 picked, not in its list now" {
			t.Errorf("%s: not exposed %v (%s)", c.name, out, why)
		}
		// another change keeps waiting for it
		if err := providerCmd([]string{"provider", "set", "relay", "name=Relay 2"}); err != nil {
			t.Fatal(err)
		}
		if q, err := provider.Find("relay"); err != nil || !slices.Equal(q.PicksAway(), []string{"glm-6.3"}) {
			t.Fatalf("%s: a rename left %v away (%v)", c.name, q.PicksAway(), err)
		}
		if err := providerCmd(c.args); err != nil {
			t.Fatal(err)
		}
		q, err := provider.Find("relay")
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, m := range q.Exposed() {
			got = append(got, m.ID)
		}
		if !slices.Equal(got, []string{"qwen-4", "deepseek-v5"}) {
			t.Errorf("%s: serves %v, want its list", c.name, got)
		}
		if err := provider.Delete("relay"); err != nil {
			t.Fatal(err)
		}
	}
}
