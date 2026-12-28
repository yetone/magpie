package gui

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/provider"
)

// Pi Roam (iwege on X: magpie added there by hand left its model list empty)
// is connected and its models picked in the window: its row has the menu and
// says a change shows as it runs, and the file Pi Roam reads holds the models
// picked, one hidden gone from it, beside the user's own endpoint.
func TestPiRoamModelList(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "AppData", "Local"))
	t.Setenv("APPDATA", filepath.Join(home, "AppData", "Roaming"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".local", "share"))
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"m1", "m2"}}); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(home, ".config", "pi", "server", "default", "models.json")
	os.MkdirAll(filepath.Dir(file), 0o755)
	os.WriteFile(file, []byte(`{"providers":{"own":{"baseUrl":"http://127.0.0.1:2/v1","api":"openai-completions","models":[{"id":"mine"}]}}}`), 0o600)
	h := Handler(nil, nil)
	call := func(method, path, body string, out any) {
		t.Helper()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
		if rec.Code != 200 {
			t.Fatalf("%s %d %s", path, rec.Code, rec.Body)
		}
		json.Unmarshal(rec.Body.Bytes(), out)
	}
	ids := func() (own int, magpie []string) {
		t.Helper()
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var f struct {
			Providers map[string]struct {
				Models []struct{ ID string }
			}
		}
		if err := json.Unmarshal(b, &f); err != nil {
			t.Fatalf("%v\n%s", err, b)
		}
		for _, m := range f.Providers["magpie"].Models {
			magpie = append(magpie, m.ID)
		}
		return len(f.Providers["own"].Models), magpie
	}
	var s stateJSON
	call("POST", "/api/agents/connect/pi-roam", "{}", &s)
	call("GET", "/api/state", "", &s)
	var r *agentJSON
	for i := range s.Agents {
		if s.Agents[i].ID == "pi-roam" {
			r = &s.Agents[i]
			continue
		}
		if s.Agents[i].MenuLive {
			t.Errorf("%s reads its list as it starts", s.Agents[i].ID)
		}
		for _, f := range s.Agents[i].Fields {
			if f.Wire && (f.Key != "provider" || s.Agents[i].ID == "ante" || s.Agents[i].ID == "gemini") {
				t.Errorf("%s's %s is what it starts on", s.Agents[i].ID, f.Key)
			}
		}
	}
	if r == nil || !r.Wired || !r.Menu || !r.MenuLive || r.Models == nil || r.Models.Shown != 2 {
		t.Fatalf("connected, its row: %+v", r)
	}
	// its one field connects it: a new session starts on what Pi Roam has
	if len(r.Fields) != 1 || r.Fields[0].Key != "provider" || !r.Fields[0].Wire {
		t.Errorf("its fields: %+v", r.Fields)
	}
	if own, m := ids(); own != 1 || strings.Join(m, " ") != "relay/m1 relay/m2" {
		t.Fatalf("connected, its file: %d of the user's, magpie's %v", own, m)
	}
	var list struct{ Count *modelCountJSON }
	call("POST", "/api/agent-models/pi-roam", `{"hidden":["relay/m2"]}`, &list)
	if list.Count == nil || list.Count.Shown != 1 {
		t.Fatalf("one hidden, the count: %+v", list.Count)
	}
	// what a change to the catalog runs (catalog.Changed)
	agent.SyncCatalog()
	if own, m := ids(); own != 1 || strings.Join(m, " ") != "relay/m1" {
		t.Fatalf("one hidden, its file: %d of the user's, magpie's %v", own, m)
	}
}
