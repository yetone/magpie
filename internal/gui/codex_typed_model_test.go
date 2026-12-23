package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// sleepy_bin_cat on X: ChatGPT's list had dropped gpt-5.6-sol, which their
// account was still answered for, and magpie wouldn't add it to Codex:
// 「codex 没有这个模型」. They got it by adding magpie to itself as a
// provider and picking codex/gpt-5.6-sol there. Typed in the Codex
// provider's own editor and saved with a setting of its own, it was
// refused with "codex has no model gpt-5.6-sol", or saved with no setting
// and offered nowhere.
func TestCodexModelTypedByHandIsSavedAndOffered(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"models":[{"slug":"gpt-5.5","display_name":"gpt-5.5","visibility":"list","priority":0},{"slug":"gpt-5.4","display_name":"gpt-5.4","visibility":"list","priority":1}]}`))
	}))
	t.Cleanup(up.Close)
	was := provider.CodexBase
	provider.CodexBase = up.URL + "/backend-api/codex"
	t.Cleanup(func() { provider.CodexBase = was })
	codexSignedInSandbox(t)

	mux := http.NewServeMux()
	providerRoutes(mux, nil)
	post := func(action, body string) {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/provider/"+action, strings.NewReader(body)))
		if w.Code != 200 {
			t.Fatalf("%s %s: %d %s", action, body, w.Code, w.Body)
		}
	}
	info := func() providerJSON {
		t.Helper()
		p, err := provider.Find("codex")
		if err != nil {
			t.Fatal(err)
		}
		return providerInfo(*p, nil)
	}
	served := func() (out []string) {
		for _, e := range provider.Catalog() {
			out = append(out, e.ID)
		}
		return out
	}

	// what the editor sends for a model typed in its add box, with an
	// effort, a price and a name set on its row before Save
	post("save", `{"id":"codex","models":["gpt-5.5","gpt-5.6-sol"],"byHand":["gpt-5.6-sol"],"modelPrefs":{"gpt-5.6-sol":{"efforts":["low","high"],"price":{"input":1,"output":2}}}}`)
	p, err := provider.Find("codex")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(p.Models, []string{"gpt-5.5", "gpt-5.6-sol"}) || !slices.Equal(p.ByHand, []string{"gpt-5.6-sol"}) {
		t.Fatalf("saved models %v, by hand %v", p.Models, p.ByHand)
	}
	if got := served(); !slices.Contains(got, "codex/gpt-5.6-sol") {
		t.Fatalf("a model typed by hand isn't offered: %v", got)
	}
	ms := info().Models
	i := slices.IndexFunc(ms, func(m modelJSON) bool { return m.ID == "gpt-5.6-sol" })
	if i < 0 {
		b, _ := json.Marshal(ms)
		t.Fatalf("no row of its own in the editor: %s", b)
	}
	if !slices.Equal(ms[i].Kept, []string{"low", "high"}) || ms[i].Price == nil || ms[i].Price.Input != 1 {
		t.Fatalf("its settings: %+v", ms[i])
	}

	// saved again with nothing typed, as an editor opened later sends it
	post("save", `{"id":"codex","models":["gpt-5.4","gpt-5.5","gpt-5.6-sol"]}`)
	if got := served(); !slices.Contains(got, "codex/gpt-5.6-sol") {
		t.Fatalf("saved again, it is no longer offered: %v", got)
	}
	// and unticked, it is gone
	post("save", `{"id":"codex","models":["gpt-5.4","gpt-5.5"]}`)
	if got := served(); slices.Contains(got, "codex/gpt-5.6-sol") {
		t.Fatalf("unticked, still offered: %v", got)
	}
}
