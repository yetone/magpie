package gui

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
)

func TestForgetSelectedSubscriptionAccounts(t *testing.T) {
	bun := testenv.Bun(t)
	sandboxHome(t)
	t.Setenv("MAGPIE_BUN", bun)
	t.Cleanup(plugin.Settle)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	fake, err := filepath.Abs("../plugin/testdata/fake/index.js")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := plugin.Add(ctx, fake); err != nil {
		t.Fatal(err)
	}
	const first, spare, keep = "first@example.test", "spare@example.test", "keep@example.test"
	keys := map[string]string{}
	for _, user := range []string{first, spare, keep} {
		key, err := plugin.Import(ctx, "fakeco", map[string]any{
			"type": "oauth", "refresh": "refresh-" + user, "access": "fake", "expires": 9e15, "accountId": user,
		})
		if err != nil {
			t.Fatal(err)
		}
		keys[user] = key
	}
	if _, err := plugin.Providers(ctx); err != nil {
		t.Fatal(err)
	}
	id := provider.PluginID("fakeco")
	if err := provider.SwitchLogin(id, first); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	providerRoutes(mux, nil)
	post := func(body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/login/forget-many", strings.NewReader(body)))
		return w
	}
	for _, body := range []string{
		`{"agent":"fakeco","users":[]}`,
		`{"users":["first@example.test"]}`,
		`{"agent":"fakeco","users":["first@example.test"," "]}`,
	} {
		if w := post(body); w.Code < 400 || len(plugin.Auths("fakeco")) != 3 {
			t.Fatalf("invalid selection changed the pool, status %d: %s", w.Code, w.Body)
		}
	}

	w := post(`{"agent":"fakeco","users":["first@example.test","spare@example.test","SPARE@example.test","gone@example.test"]}`)
	if w.Code != http.StatusOK {
		t.Fatalf("removing selected subscription accounts: status %d: %s", w.Code, w.Body)
	}
	var res struct {
		Results []struct{ User, Error string }
	}
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if len(res.Results) != 3 || res.Results[0].User != first || res.Results[0].Error != "" ||
		res.Results[1].User != spare || res.Results[1].Error != "" ||
		res.Results[2].User != "gone@example.test" || res.Results[2].Error == "" {
		t.Fatalf("results: %+v", res.Results)
	}
	if auths := plugin.Auths("fakeco"); len(auths) != 1 || auths[keys[keep]] == nil {
		t.Fatalf("only the unselected login should remain, got %d sign-ins", len(auths))
	}
	if ls := provider.Logins(id); len(ls) != 1 || ls[0].User != keep || !ls[0].Active {
		t.Fatalf("remaining logins: %+v", ls)
	}
}
