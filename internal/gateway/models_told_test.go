package gateway

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// magpieOnly are fields of a model a list gives an agent on this computer
// and another magpie, never a caller the gateway is shared with.
var magpieOnly = []string{"magpie_label", "magpie_via", "magpie_by", "magpie_prefers", "magpie_chat_pdf", "magpie_chat_office", "magpie_price", "native_endpoints", "service_tiers", "max_context_window", "web_search"}

// modelsRoutes are a GET of each route that lists models or answers one,
// with the headers it is asked with: plain, every kind, an agent's own
// shape (Cursor Private Inference, Cherry Studio, Claude Desktop), the
// headers another magpie sends set by a client that isn't one, and one
// model by its id. table: the answer is /v1/models' rows, held to
// listedFields; the rest are a client's own shapes.
var modelsRoutes = []struct {
	path    string
	headers []string
	table   bool
}{
	{"/v1/models", nil, true},
	{"/models", nil, true},
	{"/v1/models?kind=all", nil, true},
	{"/v1/models", []string{"User-Agent", "Cursor-CLI/1.0"}, true},
	{"/v1/models", []string{"User-Agent", "Mozilla/5.0 CherryStudio/2.1.2 Chrome/140 Electron/38"}, true},
	{"/v1/models", []string{"User-Agent", "Mozilla/5.0 (Macintosh) Claude/1.4 Chrome/140"}, true},
	{"/v1/models", []string{provider.DrawersHeader, "1", provider.DecidersHeader, "1", provider.PricesHeader, "1"}, true},
	{"/v1/models/fake/m1", nil, true},
	{"/v1beta/models", nil, false},
	{"/api/tags", nil, false},
	{"/muse-code/models", nil, false},
}

// modelRowsOf are the model rows of a list's or a lookup's answer.
func modelRowsOf(t *testing.T, b []byte) []map[string]any {
	t.Helper()
	var list struct {
		Data []map[string]any `json:"data"`
	}
	if err := json.Unmarshal(b, &list); err == nil && list.Data != nil {
		return list.Data
	}
	var one map[string]any
	if err := json.Unmarshal(b, &one); err != nil {
		t.Fatalf("not JSON: %s", b)
	}
	return []map[string]any{one}
}

// An X user sharing magpie asked that a gateway key be told only what it
// needs of /v1/models, after its replies stopped naming the routing
// (routingUntold). A caller the gateway is shared with (a key from the
// LAN, through Tailscale Serve, from this computer) is told each model in
// the fields clients read (listedFields) on every route that answers in
// /v1/models' rows, whatever shape its agent is given, and in none of
// magpie's own on the routes in a client's shape. An agent on this
// computer with no key, and another magpie, are told every field as
// before.
func TestSharedCallerToldModelsOnly(t *testing.T) {
	fresh(t)
	newSharedVendor(t)
	_, secrets := newCaller(t, "Mem")
	if err := settings.Save(settings.Settings{LAN: true}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { settings.Save(settings.Settings{}) })
	get := func(base, path string, hs ...string) (int, []byte) {
		t.Helper()
		req, _ := http.NewRequest("GET", base+path, nil)
		for i := 0; i+1 < len(hs); i += 2 {
			req.Header.Set(hs[i], hs[i+1])
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, b
	}
	lan := lanServer(t, New())
	here := httptest.NewServer(lanGuard(New().Handler()))
	t.Cleanup(here.Close)
	key := []string{"Authorization", "Bearer " + secrets[0]}
	shared := map[string]struct {
		base string
		hs   []string
	}{
		"lan":        {lan.URL, key},
		"tailscale":  {here.URL, append([]string{"Tailscale-User-Login", "someone@example.com"}, key...)},
		"keyed here": {here.URL, key},
	}
	for name, c := range shared {
		for _, rt := range modelsRoutes {
			code, b := get(c.base, rt.path, append(append([]string{}, c.hs...), rt.headers...)...)
			if code != http.StatusOK {
				t.Errorf("%s %s %v: %d %s", name, rt.path, rt.headers, code, b)
				continue
			}
			for _, k := range magpieOnly {
				if strings.Contains(string(b), `"`+k+`"`) {
					t.Errorf("%s %s %v: told %s: %s", name, rt.path, rt.headers, k, b)
				}
			}
			if !rt.table {
				continue
			}
			rows := modelRowsOf(t, b)
			if len(rows) == 0 {
				t.Errorf("%s %s %v: no model listed: %s", name, rt.path, rt.headers, b)
			}
			for _, m := range rows {
				for k := range m {
					if !listedFields[k] {
						t.Errorf("%s %s %v: %v told %s", name, rt.path, rt.headers, m["id"], k)
					}
				}
				if m["id"] == "" || m["object"] != "model" {
					t.Errorf("%s %s %v: a row without its id or object: %v", name, rt.path, rt.headers, m)
				}
			}
		}
	}

	// another magpie's list as its Remote magpie provider asks for it:
	// the headers a real Fetch sends, recorded
	var asked http.Header
	rec := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if asked == nil {
			asked = r.Header.Clone()
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"object":"list","data":[]}`)
	}))
	t.Cleanup(rec.Close)
	rid, err := provider.Add(provider.Provider{ID: "office", Name: "Office", Preset: provider.RemoteMagpiePreset, Key: secrets[0], Chat: rec.URL})
	if err != nil {
		t.Fatal(err)
	}
	rp, _ := provider.Find(rid)
	rp.Fetch(context.Background())
	if asked == nil || asked.Get("Authorization") != "Bearer "+secrets[0] {
		t.Fatalf("a Remote magpie's list asked with %v", asked)
	}
	var fetched []string
	for k := range asked {
		if k != "Accept-Encoding" && k != "Content-Length" {
			fetched = append(fetched, k, asked.Get(k))
		}
	}

	// told every field: an agent on this computer with no key, and
	// another magpie with the key, as a real one asks and as its requests
	// name it
	full := map[string]struct {
		base string
		hs   []string
	}{
		"here, no key":           {here.URL, nil},
		"another magpie":         {lan.URL, fetched},
		"another magpie, by req": {lan.URL, append([]string{"User-Agent", "magpie/0.1.9999", provider.DrawersHeader, "1"}, key...)},
	}
	for name, c := range full {
		for _, path := range []string{"/v1/models", "/v1/models/fake/m1"} {
			code, b := get(c.base, path, c.hs...)
			if code != http.StatusOK {
				t.Errorf("%s %s: %d %s", name, path, code, b)
				continue
			}
			for _, m := range modelRowsOf(t, b) {
				if !strings.HasSuffix(m["id"].(string), "m1") {
					continue
				}
				if _, ok := m["native_endpoints"]; !ok {
					t.Errorf("%s %s: not told native_endpoints: %v", name, path, m)
				}
				if _, ok := m["magpie_label"]; !ok && path == "/v1/models" {
					t.Errorf("%s %s: not told magpie_label: %v", name, path, m)
				}
				if _, ok := m["magpie_via"]; !ok && name != "here, no key" && path == "/v1/models" {
					t.Errorf("%s %s: not told magpie_via: %v", name, path, m)
				}
			}
		}
	}
}
