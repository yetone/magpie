package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// asterwyx on X: a routing group's note, which the user writes in its
// editor (备注), is that group's description in every list magpie gives
// one: Codex's /v1/codex/models ("<note> via magpie", the " via magpie"
// Codex's list keeps for magpie's own rows, in place of the group's
// name there), OpenAI's /v1/models, Claude
// Desktop's, Gemini CLI's and Muse's, and the line Codex's spawn_agent
// gives the group. A group without a note is described as before. The
// note is the owner's own words: a caller the gateway is shared with (a
// gateway key from the LAN) is told none of it, as with the labels.
func TestGroupNoteIsItsDescription(t *testing.T) {
	fresh(t)
	newSharedVendor(t)
	_, secrets := newCaller(t, "Mem")
	for _, g := range []provider.Group{
		{ID: "noted", Name: "Noted", Note: "fast, cheap", Members: []string{"fake/m1"}},
		{ID: "plain", Name: "Plain", Members: []string{"fake/m1"}},
	} {
		if err := provider.SaveGroup(g); err != nil {
			t.Fatal(err)
		}
	}
	here := httptest.NewServer(New().Handler())
	t.Cleanup(here.Close)
	lan := lanServer(t, New())
	get := func(base, path string, hs ...string) []byte {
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
		if res.StatusCode != http.StatusOK {
			t.Fatalf("%s %v: %d %s", path, hs, res.StatusCode, b)
		}
		return b
	}
	// described is each group's description in a list's answer
	described := func(b []byte, list, id, desc string) map[string]any {
		t.Helper()
		var v map[string]json.RawMessage
		var rows []map[string]any
		if err := json.Unmarshal(b, &v); err != nil || json.Unmarshal(v[list], &rows) != nil {
			t.Fatal(err, string(b))
		}
		out := map[string]any{}
		for _, m := range rows {
			if g, _ := m[id].(string); strings.Contains(g, "noted") || strings.Contains(g, "plain") {
				out[g] = m[desc]
			}
		}
		return out
	}
	codex := func(base string, hs ...string) map[string]any {
		return described(get(base, CodexCatalogPath+"?client_version=0.170.0", hs...), "models", "slug", "description")
	}
	if got := codex(here.URL, "Authorization", "Bearer "+TokenFor("codex")); got["group/noted"] != "fast, cheap via magpie" || got["group/plain"] != "Plain · routing group via magpie" {
		t.Errorf("/v1/codex/models: %v", got)
	}
	openai := func(base string, hs ...string) map[string]any {
		return described(get(base, "/v1/models", hs...), "data", "id", "description")
	}
	if got := openai(here.URL); got["group/noted"] != "fast, cheap" || got["group/plain"] != nil {
		t.Errorf("/v1/models: %v", got)
	}
	desktop := map[string]any{}
	for _, m := range desktopListed(t) {
		if n, _ := m["display_name"].(string); strings.HasPrefix(n, "Noted") || strings.HasPrefix(n, "Plain") {
			desktop[n[:5]] = m["description"]
		}
	}
	if d, _ := desktop["Noted"].(string); !strings.HasPrefix(d, "fast, cheap") || len(desktop) != 2 || strings.Contains(stringOf(desktop["Plain"]), "fast") {
		t.Errorf("Claude Desktop's /v1/models: %v", desktop)
	}
	gemini := described(get(here.URL, "/v1beta/models"), "models", "name", "description")
	if gemini["models/group/noted"] != "fast, cheap · via magpie" || gemini["models/group/plain"] != "routing group · via magpie" {
		t.Errorf("/v1beta/models: %v", gemini)
	}
	muse := map[string]any{}
	var ml struct {
		Data []struct {
			ID   string         `json:"id"`
			Meta map[string]any `json:"metadata"`
		} `json:"data"`
	}
	json.Unmarshal(get(here.URL, "/muse-code/models"), &ml)
	for _, m := range ml.Data {
		if mc, _ := m.Meta["muse-code"].(map[string]any); mc != nil {
			muse[m.ID] = mc["description"]
		}
	}
	if muse["group/noted"] != "fast, cheap · via magpie" || muse["group/plain"] != "via magpie" {
		t.Errorf("/muse-code/models: %v", muse)
	}
	spawn := map[string]string{}
	for _, c := range spawnChoices(httptest.NewRequest("POST", "/v1/responses", nil), "fake/m1", false) {
		spawn[c.slug] = c.name
	}
	if spawn["group/noted"] != "Noted · routing group · fast, cheap" || spawn["group/plain"] != "Plain · routing group" {
		t.Errorf("spawn_agent's lines: %v", spawn)
	}

	// shared: a gateway key from another computer is told no note
	key := []string{"Authorization", "Bearer " + secrets[0]}
	for name, got := range map[string]map[string]any{
		"/v1/codex/models": codex(lan.URL, key...),
		"/v1/models":       openai(lan.URL, key...),
		"/v1beta/models":   described(get(lan.URL, "/v1beta/models", key...), "models", "name", "description"),
	} {
		if len(got) == 0 {
			t.Errorf("%s from the LAN lists no group", name)
		}
		for id, d := range got {
			if strings.Contains(stringOf(d), "fast, cheap") {
				t.Errorf("%s from the LAN: %s is described %q", name, id, d)
			}
		}
	}
}

// stringOf is v as a string, "" for none.
func stringOf(v any) string {
	s, _ := v.(string)
	return s
}
