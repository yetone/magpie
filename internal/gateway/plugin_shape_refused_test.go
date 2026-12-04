package gateway

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
)

// agyTUIRefusal is agy-tui's 400 over a part agy can't be given, which
// another member's API takes as it is.
const agyTUIRefusal = `{"error":{"message":"agy-tui takes images and videos sent inline (a data: URL), not a link to one","type":"agy_tui_error"}}`

// A plugin that turns a request away over something it alone can't send
// on says so in provider.ShapeRefusedHeader, and a routing group asks its
// next member instead of ending there, the plugin not resting for it
// (mayne_wong on X: a group of agy-tui then agy-cli ended at agy-tui's
// 400, which agy-cli would have taken). The same 400 without the header
// is the request's own fault and ends the group, as before; a vendor
// that isn't a plugin saying it is not taken at its word; and the agent
// never sees the header.
func TestPluginShapeRefusalAsksTheNextMember(t *testing.T) {
	bun := testenv.Bun(t)
	fresh(t)
	t.Setenv("MAGPIE_BUN", bun)
	t.Cleanup(plugin.Settle)

	var mark atomic.Bool
	up := testenv.FakeVendor(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		if mark.Load() {
			w.Header().Set(provider.ShapeRefusedHeader, "1")
		}
		w.WriteHeader(http.StatusBadRequest)
		io.WriteString(w, agyTUIRefusal)
	}))
	defer up.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	abs, _ := filepath.Abs("../plugin/testdata/fake/index.js")
	if _, err := plugin.Add(ctx, abs); err != nil {
		t.Fatal(err)
	}
	if _, err := plugin.Providers(ctx); err != nil {
		t.Fatal(err)
	}
	st, err := provider.StartPluginSignIn("fakeco", 1, map[string]string{"where": "work", "team": "full"})
	if err != nil {
		t.Fatal(err)
	}
	if err := provider.SubmitSignInCallback(st.ID, "good"); err != nil {
		t.Fatal(err)
	}
	if _, err := plugin.Providers(ctx); err != nil {
		t.Fatal(err)
	}

	next := &scripted{replies: []reply{{200, "", chatOK}}}
	scriptedOn(t, "next", provider.Chat, next)
	// a vendor that isn't a plugin, saying the same with the header
	relay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set(provider.ShapeRefusedHeader, "1")
		w.WriteHeader(http.StatusBadRequest)
		io.WriteString(w, agyTUIRefusal)
	}))
	t.Cleanup(relay.Close)
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Key: "k", Models: []string{"m"}, Chat: relay.URL + "/v1"}); err != nil {
		t.Fatal(err)
	}
	for _, g := range []provider.Group{
		{Name: "Agy", Members: []string{"fakeco/fake-1", "next/m"}, Routing: provider.Ordered},
		{Name: "Relayed", Members: []string{"relay/m", "next/m"}, Routing: provider.Ordered},
	} {
		if err := provider.SaveGroup(g); err != nil {
			t.Fatal(err)
		}
	}

	s := New()
	ask := func(group string) (*httptest.ResponseRecorder, Route) {
		t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"group/`+group+`","messages":[{"role":"user","content":"hi"}]}`))
		s.Handler().ServeHTTP(rec, req)
		return rec, lastRoute(s)
	}

	mark.Store(true)
	for i := 1; i <= 2; i++ {
		rec, r := ask("agy")
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), "hello") || next.n != i {
			t.Fatalf("request %d, the plugin saying so: %d %s (next asked %d, tries %+v)", i, rec.Code, rec.Body, next.n, lastRoute(s).Tries)
		}
		if len(r.Tries) != 2 || r.Tries[0].Status != 400 || r.Tries[0].Fail != failShape || r.Tries[0].Rest != nil {
			t.Fatalf("request %d: tries %+v; want the plugin's 400 a shape refusal, not rested, then the next", i, r.Tries)
		}
		for _, h := range []string{provider.ShapeRefusedHeader, shapeToldHeader} {
			if got := rec.Header().Get(h); got != "" {
				t.Errorf("request %d: the agent was told %s: %q", i, h, got)
			}
		}
	}

	mark.Store(false)
	next.n = 0
	if rec, r := ask("agy"); rec.Code != 400 || !strings.Contains(rec.Body.String(), "not a link to one") || next.n != 0 || len(r.Tries) != 1 {
		t.Fatalf("the plugin saying nothing: %d %s (next asked %d, tries %+v); want its 400, the group ended there", rec.Code, rec.Body, next.n, r.Tries)
	}

	if rec, r := ask("relayed"); rec.Code != 400 || next.n != 0 || len(r.Tries) != 1 {
		t.Fatalf("a vendor saying it: %d %s (next asked %d, tries %+v); want its 400, the group ended there", rec.Code, rec.Body, next.n, r.Tries)
	}
}
