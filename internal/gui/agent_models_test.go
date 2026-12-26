package gui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// The Agents page's model list for an agent: every model it may be shown,
// the one it's set to marked and never taken out.
func TestAgentModelsAPI(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("CODEX_HOME", filepath.Join(home, ".codex"))
	os.MkdirAll(filepath.Join(home, ".codex"), 0o755)
	os.WriteFile(filepath.Join(home, ".codex", "config.toml"), []byte("model = \"magpie/relay/m1\"\n"), 0o600)
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"m1", "m2", "m3"}}); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	agentModelsAPI(mux)
	call := func(method, body string) (out struct {
		Models []agentModelJSON
		Count  *modelCountJSON
	}) {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(method, "/api/agent-models/codex", strings.NewReader(body)))
		if w.Code != 200 {
			t.Fatalf("%s %d %s", method, w.Code, w.Body)
		}
		json.Unmarshal(w.Body.Bytes(), &out)
		return out
	}
	find := func(ms []agentModelJSON, id string) agentModelJSON {
		for _, m := range ms {
			if m.ID == id {
				return m
			}
		}
		t.Fatalf("no %s in %+v", id, ms)
		return agentModelJSON{}
	}
	got := call("GET", "")
	if m := find(got.Models, "relay/m1"); !m.InUse || m.Hidden || m.Group != "Relay" {
		t.Fatalf("%+v", m)
	}
	if m := find(got.Models, "relay/m2"); m.InUse || m.Hidden {
		t.Fatalf("%+v", m)
	}
	// the one in use stays whatever is asked
	got = call("POST", `{"hidden":["relay/m1","relay/m2"]}`)
	if saved := settings.Load().HiddenModels["codex"]; !slices.Equal(saved, []string{"relay/m2"}) {
		t.Fatalf("saved %v", saved)
	}
	if !find(got.Models, "relay/m2").Hidden || find(got.Models, "relay/m1").Hidden ||
		got.Count == nil || got.Count.Shown != got.Count.Listed-1 {
		t.Fatalf("%+v %+v", got.Models, got.Count)
	}
	if c := modelCount("codex"); !reflect.DeepEqual(c, got.Count) {
		t.Fatalf("count %+v, answered %+v", c, got.Count)
	}
	got = call("POST", `{"hidden":[]}`)
	if got.Count.Shown != got.Count.Listed {
		t.Fatalf("%+v", got.Count)
	}
}

// codexBackground are Codex's pickers of its background work's models, its
// compaction's and its memories': the two that offer a model left out of
// Codex's list (#11568).
var codexBackground = []string{"compact_model", "memories"}

// sessionFields are Codex's fields without those two.
func sessionFields(a *agent.Agent) []fieldJSON {
	return slices.DeleteFunc(slices.Clone(agentFields(a, a.Values())), func(f fieldJSON) bool {
		return slices.Contains(codexBackground, f.Key)
	})
}

// offering are the keys of a's pickers that offer the model id.
func offering(a *agent.Agent, id string) (keys []string) {
	vals := a.Values()
	for _, f := range append(slices.Clone(agentFields(a, vals)), ownFields(a, vals)...) {
		if slices.ContainsFunc(f.Options, func(o agent.Option) bool { return o.Ref == id }) {
			keys = append(keys, f.Key)
		}
	}
	return keys
}

// Every model taken out of an agent's lists leaves its pickers no catalog
// entry, yet the line under its name stays, "Showing 0 / N", as the way to
// put them back (#356).
func TestAgentModelLineAllHidden(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("CODEX_HOME", filepath.Join(home, ".codex"))
	os.MkdirAll(filepath.Join(home, ".codex"), 0o755)
	os.WriteFile(filepath.Join(home, ".codex", "config.toml"), []byte("model = \"gpt-5.5\"\n"), 0o600)
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"m1", "m2"}}); err != nil {
		t.Fatal(err)
	}
	a, err := agent.Find("codex")
	if err != nil {
		t.Fatal(err)
	}
	// the line with every field, the same as with the session's alone
	line := func() *modelCountJSON {
		c, own := agentModelCount(a, agentFields(a, a.Values())), agentModelCount(a, sessionFields(a))
		if !reflect.DeepEqual(c, own) {
			t.Fatalf("with every field %+v, without the background work's %+v", c, own)
		}
		return c
	}
	c := line()
	if c == nil || c.Shown != c.Listed || c.Listed < 2 {
		t.Fatalf("all shown: %+v", c)
	}
	var all []string
	listed, _ := provider.ListedFor("codex")
	for _, e := range listed {
		all = append(all, e.ID)
	}
	if err := provider.SetHiddenModels("codex", all); err != nil {
		t.Fatal(err)
	}
	if takesCatalog(sessionFields(a)) {
		t.Fatal("a picker still lists a catalog entry; the case isn't reached")
	}
	// its compaction's still offers each (its memories take magpie's models
	// only once Codex is on magpie, below)
	for _, id := range all {
		if got := offering(a, id); !slices.Equal(got, codexBackground[:1]) {
			t.Fatalf("all hidden: %s is offered by %v", id, got)
		}
	}
	if c := line(); c == nil || c.Shown != 0 || c.Listed != len(all) {
		t.Fatalf("all hidden: %+v", c)
	}
	provider.SetHiddenModels("codex", nil)
	if c := line(); c == nil || c.Shown != c.Listed {
		t.Fatalf("put back: %+v", c)
	}

	// Codex on magpie: every picker of a model offers one shown, and the
	// background work's two alone one left out
	if err := a.Field("model").Set("relay/m1"); err != nil {
		t.Fatal(err)
	}
	if got, want := offering(a, "relay/m2"), []string{"model", "subagent", "subagent_model", "compact_model", "memories"}; !slices.Equal(got, want) {
		t.Fatalf("shown: relay/m2 is offered by %v, want %v", got, want)
	}
	if err := provider.SetHiddenModels("codex", all); err != nil {
		t.Fatal(err)
	}
	if got := offering(a, "relay/m2"); !slices.Equal(got, codexBackground) {
		t.Fatalf("all hidden, on magpie: relay/m2 is offered by %v, want %v", got, codexBackground)
	}
	if c := line(); c == nil || c.Shown != 0 || c.Listed != len(all) {
		t.Fatalf("all hidden, on magpie: %+v", c)
	}
}

// Cursor Private Inference has no field picking among the catalog, yet its
// own picker is the gateway's list as its key is shown it (mamba on
// Discord: its models couldn't be picked in magpie), so its row counts the
// models shown, as Claude Desktop's does, and its list picks them.
func TestCursorLocalModelLine(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"m1", "m2"}}); err != nil {
		t.Fatal(err)
	}
	a, err := agent.Find(agent.CursorLocalID)
	if err != nil {
		t.Fatal(err)
	}
	if takesCatalog(agentFields(a, a.Values())) {
		t.Fatal("a field of its picks among the catalog; the case isn't reached")
	}
	line := func() *modelCountJSON { return agentModelCount(a, agentFields(a, a.Values())) }
	c := line()
	if c == nil || c.Shown != c.Listed || c.Listed < 2 {
		t.Fatalf("no line, or not all shown: %+v", c)
	}
	if err := provider.SetHiddenModels(agent.CursorLocalID, []string{"relay/m2"}); err != nil {
		t.Fatal(err)
	}
	if c := line(); c == nil || c.Shown != c.Listed-1 {
		t.Fatalf("one taken out: %+v", c)
	}
}

// An agent's list switched to "only models I pick" (nianlee-official,
// #1337), through the page's own handler: the switch is the agent's, what
// is ticked is what is saved (the model it is set to among it), a model
// that comes later is listed unticked, a list still sending what it hides
// is read as picks, and with none picked the line under its name stays.
func TestAgentModelsOnlyPicked(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("CODEX_HOME", filepath.Join(home, ".codex"))
	os.MkdirAll(filepath.Join(home, ".codex"), 0o755)
	setModel := func(m string) {
		os.WriteFile(filepath.Join(home, ".codex", "config.toml"), []byte("model = \""+m+"\"\n"), 0o600)
	}
	setModel("magpie/relay/a1")
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"a1", "a2", "a3"}}); err != nil {
		t.Fatal(err)
	}
	h := Handler(nil, nil)
	call := func(method, body string) (out struct {
		Models []agentModelJSON
		Count  *modelCountJSON
		Only   bool
	}) {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(method, "/api/agent-models/codex", strings.NewReader(body)))
		if w.Code != 200 {
			t.Fatalf("%s %s: %d %s", method, body, w.Code, w.Body)
		}
		json.Unmarshal(w.Body.Bytes(), &out)
		return out
	}
	off := func(ms []agentModelJSON) (out []string) {
		for _, m := range ms {
			if m.Hidden {
				out = append(out, m.ID)
			}
		}
		return out
	}
	if got := call("GET", ""); got.Only {
		t.Fatal("a new agent is shown only its picks")
	}
	if got := call("POST", `{"hidden":["relay/a3"]}`); got.Only || !slices.Equal(off(got.Models), []string{"relay/a3"}) {
		t.Fatalf("hidden: %+v", got)
	}
	// on: the same shown, a3 still off
	if got := call("POST", `{"only":true}`); !got.Only || !slices.Equal(off(got.Models), []string{"relay/a3"}) {
		t.Fatalf("switched on: %+v", got)
	}
	if got := call("GET", ""); !got.Only {
		t.Fatal("the switch isn't kept")
	}
	// what is ticked is saved; the one in use stays whatever is asked
	got := call("POST", `{"shown":["relay/a2"]}`)
	if saved := settings.Load().PickedModels["codex"]; !slices.Equal(saved, []string{"relay/a1", "relay/a2"}) {
		t.Fatalf("saved %v", saved)
	}
	if !slices.Equal(off(got.Models), []string{"relay/a3"}) || got.Count.Shown != 2 || got.Count.Listed != 3 {
		t.Fatalf("%+v %+v", got.Models, got.Count)
	}
	// a provider added since: its model is listed, unticked
	if err := provider.Save(provider.Provider{ID: "fresh", Name: "Fresh", Key: "k", Chat: "http://127.0.0.1:2/v1", Models: []string{"x1"}}); err != nil {
		t.Fatal(err)
	}
	if got := call("GET", ""); !slices.Equal(off(got.Models), []string{"relay/a3", "fresh/x1"}) {
		t.Fatalf("a new provider's model: hidden %v", off(got.Models))
	}
	// a list opened before the switch sends what it hides: the rest it
	// lists are the picks
	if got := call("POST", `{"hidden":["relay/a2","relay/a3"]}`); !got.Only || !slices.Equal(off(got.Models), []string{"relay/a2", "relay/a3"}) {
		t.Fatalf("hidden sent in picks: %+v", off(got.Models))
	}

	// none picked and the agent set to none of them: the line stays, the
	// way back to the list
	setModel("gpt-5.5")
	call("POST", `{"shown":[]}`)
	a, err := agent.Find("codex")
	if err != nil {
		t.Fatal(err)
	}
	if takesCatalog(sessionFields(a)) {
		t.Fatal("a picker still lists a catalog entry; the case isn't reached")
	}
	for _, fields := range [][]fieldJSON{agentFields(a, a.Values()), sessionFields(a)} {
		if c := agentModelCount(a, fields); c == nil || c.Shown != 0 {
			t.Fatalf("none picked: %+v", c)
		}
	}

	// off: what is shown stays, and a model that comes later shows
	call("POST", `{"shown":["relay/a1"]}`)
	if got := call("POST", `{"only":false}`); got.Only || !slices.Equal(off(got.Models), []string{"relay/a2", "relay/a3", "fresh/x1"}) {
		t.Fatalf("switched off: %+v", off(got.Models))
	}
	if err := provider.Save(provider.Provider{ID: "fresh", Name: "Fresh", Key: "k", Chat: "http://127.0.0.1:2/v1", Models: []string{"x1", "x2"}}); err != nil {
		t.Fatal(err)
	}
	if got := call("GET", ""); slices.Contains(off(got.Models), "fresh/x2") {
		t.Fatalf("switched off, a new model hidden: %v", off(got.Models))
	}
}

// Antigravity's app takes no more than 32 of a gateway's models
// (gateway.AntigravityMenuMax), so its row's count carries that cap for
// the row to say when more are picked (0xBCD18E on X); the Codex app's
// carries its 100 (#1262), and an agent whose menu takes every model none.
func TestAntigravityModelLineCarriesItsMenuCap(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("CODEX_HOME", filepath.Join(home, ".codex"))
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"m1", "m2"}}); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]int{"antigravity": gateway.AntigravityMenuMax, "codex": 100, agent.CursorLocalID: 0} {
		a, err := agent.Find(id)
		if err != nil {
			t.Fatal(err)
		}
		if c := agentModelCount(a, agentFields(a, a.Values())); c == nil || c.Menu != want || c.Shown < 2 {
			t.Errorf("%s: %+v, want menu %d", id, c, want)
		}
	}
}

// Neo on Discord: Antigravity's picker had efforts for the first models
// and none for later ones with the same efforts on, which read as a bug.
// Each effort is an entry of the app's 32, so its row's count names the
// models the gateway's catalog lists with no effort to pick, and the 32,
// for the row to say why; an agent whose menu lists no efforts names none.
func TestAntigravityModelLineNamesModelsWithoutEfforts(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("CODEX_HOME", filepath.Join(home, ".codex"))
	var ids []string
	var models []catalog.Model
	for i := range 20 {
		id := fmt.Sprintf("gemini-4-m%02d", i)
		ids = append(ids, id)
		models = append(models, catalog.Model{ID: id, Name: fmt.Sprintf("Gemini 4 M%02d", i), Efforts: []string{"low", "medium", "high"}})
	}
	if err := provider.Save(provider.Provider{ID: "casa", Name: "casa", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: ids}); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive("casa", "http://127.0.0.1:1/v1", models); err != nil {
		t.Fatal(err)
	}
	// 20 models and 12 entries over: the room goes a pair at a time, so
	// the first twelve have medium and high and the last eight none
	var want []string
	for i := 12; i < 20; i++ {
		want = append(want, fmt.Sprintf("Gemini 4 M%02d", i))
	}
	for id, named := range map[string]bool{"antigravity": true, "codex": false} {
		a, err := agent.Find(id)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(agentModelCount(a, agentFields(a, a.Values())))
		var got struct {
			Unleveled []string `json:"unleveled"`
			Entries   int      `json:"entries"`
		}
		if err := json.Unmarshal(b, &got); err != nil {
			t.Fatal(err)
		}
		// by the names the app shows them by, the provider after them or not
		for i, n := range got.Unleveled {
			got.Unleveled[i], _, _ = strings.Cut(n, " · ")
		}
		if named && (!slices.Equal(got.Unleveled, want) || got.Entries != gateway.AntigravityMenuMax) {
			t.Errorf("%s: %s, want unleveled %v and entries %d", id, b, want, gateway.AntigravityMenuMax)
		}
		if !named && (got.Unleveled != nil || got.Entries != 0) {
			t.Errorf("%s: %s, want none unleveled", id, b)
		}
	}
}
