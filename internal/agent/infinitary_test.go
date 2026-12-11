package agent

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// Infinitary (#8465) reaches the gateway as a Custom API connection, and
// its requests carry no User-Agent (node:http, customApiTransport.ts), so
// it is known by the key it is given, magpie-infinitary, which the gateway
// reads as the id after "magpie-", or by its address,
// <gateway>/agent/infinitary/v1. Since jinpwng asked on X it is an agent
// row too: magpie writes a connection file of its own (infinitary.go),
// and stays a client the gateway names.
func TestInfinitaryIsAClient(t *testing.T) {
	a, _ := FindIn(ClientsIn(All()), "infinitary")
	if a == nil || a.Name != "Infinitary" || a.Icon != "infinitary-color" {
		t.Fatalf("Infinitary's client entry = %+v", a)
	}
	if len(a.UA) != 0 {
		t.Errorf("Infinitary sends no User-Agent, but is matched by %q", a.UA)
	}
	n := 0
	for _, c := range ClientsIn(All()) {
		if c.ID == "infinitary" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("Infinitary is listed %d times among the clients", n)
	}
	if !usage.IsAgent("infinitary") || usage.AgentName("infinitary") != "Infinitary" || usage.AgentOf("infinitary") != "infinitary" {
		t.Errorf("the key's id isn't known: IsAgent %v, name %q, id %q", usage.IsAgent("infinitary"), usage.AgentName("infinitary"), usage.AgentOf("infinitary"))
	}
	if _, err := os.Stat(filepath.Join("..", "gui", "assets", "icons", "infinitary-color.svg")); err != nil {
		t.Errorf("Infinitary has no icon file: %v", err)
	}
}

// infinitaryModelKeysRead are the keys of a model Infinitary's connection
// file reader takes (MODEL_KEYS, src/core/pi/customApiFile.ts at
// 5569c4000); any other is listed on the connection as not used.
var infinitaryModelKeysRead = []string{"id", "name", "api", "baseUrl", "reasoning", "thinkingLevelMap", "input", "cost", "contextWindow", "maxTokens", "compat", "headers", "samplingParams", "samplingParamsByThinkingLevel", "infinitary"}

// infinitaryFormat checks raw, a provider of a connection file, against
// what Infinitary's reader refuses or lists as not used: it refuses a
// connection whole for more than 100 models, a model twice, a limit that
// isn't a whole number over 0, an input other than text and image, or a
// thinking level it doesn't know; it says an apiKey, a model's own api,
// baseUrl or headers, and compat or a level map without reasoning go
// unused.
func infinitaryFormat(t *testing.T, raw []byte) (baseURL string, ids []string) {
	t.Helper()
	var p map[string]json.RawMessage
	if err := json.Unmarshal(raw, &p); err != nil {
		t.Fatalf("%v\n%s", err, raw)
	}
	for k := range p {
		if !slices.Contains([]string{"name", "baseUrl", "api", "models"}, k) {
			t.Errorf("provider key %q, which Infinitary doesn't take from magpie (an apiKey is never read)", k)
		}
	}
	var api string
	json.Unmarshal(p["baseUrl"], &baseURL)
	json.Unmarshal(p["api"], &api)
	if api != "openai-completions" {
		t.Errorf("api %q", api)
	}
	var models []map[string]any
	if err := json.Unmarshal(p["models"], &models); err != nil {
		t.Fatalf("models: %v", err)
	}
	if len(models) == 0 || len(models) > 100 {
		t.Errorf("%d models: Infinitary refuses a connection of more than 100", len(models))
	}
	for _, m := range models {
		id, _ := m["id"].(string)
		if id == "" || len(id) > 256 {
			t.Errorf("model id %q", id)
		}
		if slices.Contains(ids, id) {
			t.Errorf("%s listed twice", id)
		}
		ids = append(ids, id)
		for k := range m {
			if !slices.Contains(infinitaryModelKeysRead, k) || k == "api" || k == "baseUrl" || k == "headers" || k == "compat" {
				t.Errorf("%s: %q, which Infinitary lists as not used", id, k)
			}
		}
		for _, k := range []string{"contextWindow", "maxTokens"} {
			n, ok := m[k].(float64)
			if !ok || n <= 0 || n != float64(int(n)) {
				t.Errorf("%s: %s %v", id, k, m[k])
			}
		}
		if in, ok := m["input"]; ok {
			for _, x := range in.([]any) {
				if x != "text" && x != "image" {
					t.Errorf("%s: input %v", id, in)
				}
			}
		}
		if lv, ok := m["thinkingLevelMap"].(map[string]any); ok {
			if m["reasoning"] != true {
				t.Errorf("%s: a level map with no reasoning goes unused", id)
			}
			for l, v := range lv {
				if !slices.Contains([]string{"off", "minimal", "low", "medium", "high", "xhigh", "max"}, l) {
					t.Errorf("%s: level %q", id, l)
				}
				if s, ok := v.(string); v != nil && (!ok || len(s) > 64) {
					t.Errorf("%s: level %s = %v", id, l, v)
				}
			}
		}
		if c, ok := m["cost"].(map[string]any); ok {
			for k, v := range c {
				if n, ok := v.(float64); !slices.Contains([]string{"input", "output", "cacheRead", "cacheWrite"}, k) || !ok || n < 0 || n > 1_000_000 {
					t.Errorf("%s: cost %s %v", id, k, v)
				}
			}
		}
	}
	return baseURL, ids
}

// Connect writes magpie's connection into a file of magpie's own, which
// the user chooses in Infinitary; Infinitary's account store and settings
// are never written. Sync follows the catalog, Disconnect takes the
// connection out and leaves the file.
func TestInfinitaryConnectionFile(t *testing.T) {
	home := syncHome(t)
	if err := provider.Save(provider.Provider{ID: "resp", Name: "Resp", Key: "k", Responses: "http://127.0.0.1:1/v1", Models: []string{"gpt-5.5"}}); err != nil {
		t.Fatal(err)
	}
	a := infinitary(home, filepath.Join(home, ".config"))
	if a.Detected() {
		t.Fatal("found with no Infinitary here")
	}
	if !slices.ContainsFunc(All(), func(x *Agent) bool { return x.ID == "infinitary" }) {
		t.Fatal("Infinitary is not among the agents")
	}
	data := infinitaryDir(home, filepath.Join(home, ".config"))
	writeFile(t, filepath.Join(data, "accounts", "registry.json"), `{"accounts":[]}`)
	if !a.Detected() {
		t.Fatalf("not found with its data folder %s", data)
	}
	before := snapshot(t, data)

	path := filepath.Join(appdir.Config(), "infinitary", "models.json")
	if a.Path != path {
		t.Fatalf("path %s, want %s", a.Path, path)
	}
	f := a.Field("provider")
	if f.Get() != "" {
		t.Fatalf("connected before Connect: %q", f.Get())
	}
	// Disconnect with no file writes none
	if err := f.Set(""); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("Disconnect made the file: %v", err)
	}
	if err := f.Set(magpieID); err != nil {
		t.Fatal(err)
	}
	if f.Get() != magpieID || !a.Wired() {
		t.Fatalf("not connected: %q", f.Get())
	}
	var file struct {
		Providers map[string]json.RawMessage `json:"providers"`
	}
	if err := json.Unmarshal([]byte(readFile(path)), &file); err != nil {
		t.Fatalf("%v\n%s", err, readFile(path))
	}
	base, ids := infinitaryFormat(t, file.Providers[magpieID])
	if base != gateway.AgentURL(gateway.URL(), "infinitary")+"/v1" {
		t.Errorf("baseUrl %s", base)
	}
	for _, id := range []string{"relay/glm-4.6", "resp/gpt-5.5"} {
		if !slices.Contains(ids, id) {
			t.Errorf("%s not listed: %v", id, ids)
		}
	}
	if strings.Contains(readFile(path), gateway.Token) && strings.Contains(readFile(path), "apiKey") {
		t.Error("the file carries a key")
	}
	where, key := a.ChosenIn()
	if where != "Settings › Intelligence › Connection file" || key != gateway.TokenFor("infinitary") {
		t.Errorf("ChosenIn = %q, %q", where, key)
	}

	// a model magpie adds is in the file on the next sync
	if err := provider.Save(provider.Provider{ID: "more", Name: "More", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"m-added"}}); err != nil {
		t.Fatal(err)
	}
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	json.Unmarshal([]byte(readFile(path)), &file)
	if _, ids := infinitaryFormat(t, file.Providers[magpieID]); !slices.Contains(ids, "more/m-added") {
		t.Errorf("a model added isn't synced: %v", ids)
	}

	if err := f.Set(""); err != nil {
		t.Fatal(err)
	}
	if f.Get() != "" || a.Wired() {
		t.Fatal("still connected after Disconnect")
	}
	file.Providers = nil
	json.Unmarshal([]byte(readFile(path)), &file)
	if _, ok := file.Providers[magpieID]; ok {
		t.Errorf("after Disconnect: %s", readFile(path))
	}
	// off, a sync leaves it off
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if f.Get() != "" {
		t.Error("a sync connected it again")
	}
	if after := snapshot(t, data); !maps2Equal(before, after) {
		t.Errorf("Infinitary's own folder changed:\nbefore %v\nafter  %v", before, after)
	}
}

// Infinitary refuses a connection of more than 100 models whole, so the
// file lists the first 100 of the models picked for it.
func TestInfinitaryHundredModels(t *testing.T) {
	syncHome(t)
	ms := make([]string, 150)
	for i := range ms {
		ms[i] = fmt.Sprintf("m%03d", i)
	}
	if err := provider.Save(provider.Provider{ID: "big", Name: "Big", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: ms}); err != nil {
		t.Fatal(err)
	}
	if n := len(sharedModels("infinitary")); n <= InfinitaryMaxModels {
		t.Fatalf("only %d models to list", n)
	}
	b, _ := json.Marshal(infinitaryProviderJSON(gateway.URL()))
	if _, ids := infinitaryFormat(t, b); len(ids) != InfinitaryMaxModels {
		t.Errorf("%d models listed", len(ids))
	}
}

// A model that thinks keeps Pi's thinking levels beside reasoning; one that
// doesn't has none, which Infinitary would say goes unused, and a limit
// that isn't a whole number over 0 is never written.
func TestInfinitaryModelEntry(t *testing.T) {
	levels := map[string]any{"off": nil, "low": "low", "high": "high"}
	got := infinitaryModel(map[string]any{"id": "a", "name": "A", "reasoning": true, "thinkingLevelMap": levels, "contextWindow": 200000, "maxTokens": 32000, "api": "anthropic-messages", "baseUrl": "x", "compat": map[string]any{}})
	want := map[string]any{"id": "a", "name": "A", "reasoning": true, "thinkingLevelMap": levels, "contextWindow": 200000, "maxTokens": 32000}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("thinking model: %v", got)
	}
	got = infinitaryModel(map[string]any{"id": "b", "reasoning": false, "thinkingLevelMap": levels, "contextWindow": 0})
	if _, ok := got["thinkingLevelMap"]; ok {
		t.Errorf("a level map without reasoning: %v", got)
	}
	if n, _ := got["contextWindow"].(int); n <= 0 {
		t.Errorf("window %v", got["contextWindow"])
	}
	if n, _ := got["maxTokens"].(int); n <= 0 || n > got["contextWindow"].(int) {
		t.Errorf("output %v", got["maxTokens"])
	}
	b, _ := json.Marshal(map[string]any{"name": "magpie", "baseUrl": "http://127.0.0.1:1/agent/infinitary/v1", "api": "openai-completions", "models": []any{got, infinitaryModel(map[string]any{"id": "a", "reasoning": true, "thinkingLevelMap": levels, "contextWindow": 1, "maxTokens": 1})}})
	infinitaryFormat(t, b)
}

// snapshot is each file under dir with its contents.
func snapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			out[p] = readFile(p)
		}
		return nil
	})
	return out
}

func maps2Equal(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if w, ok := b[k]; !ok || w != v {
			return false
		}
	}
	return true
}

// infinitaryDirOn is Electron's appData/infinitary on each system.
func TestInfinitaryDirOn(t *testing.T) {
	for _, c := range []struct{ goos, appData, want string }{
		{"darwin", "", filepath.Join("/h", "Library", "Application Support", "infinitary")},
		{"windows", `C:\Users\u\AppData\Roaming`, filepath.Join(`C:\Users\u\AppData\Roaming`, "infinitary")},
		{"windows", "", filepath.Join("/h", "AppData", "Roaming", "infinitary")},
		{"linux", "", filepath.Join("/cfg", "infinitary")},
	} {
		if got := infinitaryDirOn(c.goos, "/h", "/cfg", c.appData); got != c.want {
			t.Errorf("%s: %s, want %s", c.goos, got, c.want)
		}
	}
}
