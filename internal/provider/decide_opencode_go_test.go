package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
)

// OpenCode Go marks its decision models in its model list ("type":
// "decision") and answers them at its System One API, which lists none: a
// GET of its /models there is an empty 404. The provider's test asked there
// for its decision models and showed its decide line ✗ ("404 Not Found")
// under a key that answers there. The models its list marks are the ones
// tested: the first is asked the smallest question, as a plugin's is.
func TestOpenCodeGoDecideTest(t *testing.T) {
	detectHome(t)
	var mu sync.Mutex
	var asked []string
	listed := 0
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/inference/go/systemone/v1/models":
			// what Go's gateway answers there: nothing, a 404
			mu.Lock()
			listed++
			mu.Unlock()
			w.WriteHeader(http.StatusNotFound)
		case "/inference/go/systemone/v1/systemone":
			var q struct{ Model string }
			json.NewDecoder(r.Body).Decode(&q)
			mu.Lock()
			asked = append(asked, q.Model)
			mu.Unlock()
			w.Write([]byte(`{"model":"` + q.Model + `","answers":{"ok":{"type":"noul","noul":1}}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer up.Close()
	p, err := FromPreset("opencode-go")
	if err != nil {
		t.Fatal(err)
	}
	p.Key = "sk-go"
	p.Decide = up.URL + "/inference/go/systemone/v1"
	if err := Save(p); err != nil {
		t.Fatal(err)
	}
	live := []catalog.Model{
		{ID: "deepseek-v4.1-flash"},
		{ID: "jev-1.14", Name: "Jev 1.14", Decides: true, Context: 64_000},
		{ID: "gemini-decision-1", Name: "Gemini Decision 1", Decides: true, Context: 262_144, Images: true},
	}
	if err := catalog.SaveLive(p.ID, p.Chat, live); err != nil {
		t.Fatal(err)
	}
	found, err := Find(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	rs := found.testDecide(found.Via(context.Background()))
	if len(rs) != 1 || !rs[0].OK || rs[0].Protocol != "decide" || rs[0].Model != "jev-1.14" {
		t.Fatalf("decide test: %+v", rs)
	}
	mu.Lock()
	defer mu.Unlock()
	if !slices.Equal(asked, []string{"jev-1.14"}) {
		t.Fatalf("asked: %v", asked)
	}
	if listed != 0 {
		t.Fatalf("the decision base's /models was asked %d time(s): Go lists none there", listed)
	}
}
