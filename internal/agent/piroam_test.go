package agent

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tidwall/gjson"
	"github.com/tidwall/jsonc"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// piRoamUser is a models.json its user wrote by hand: comments, an endpoint
// of their own, a trailing comma and no newline at the end.
const piRoamUser = `// my models
{
    "providers": {
        /* the box downstairs */
        "ollama": {
            "baseUrl": "http://localhost:11434/v1", "api": "openai-completions",
            "apiKey": "ollama-key", // not a secret
            "models": [ { "id": "qwen", "contextWindow": 32768 }, ],
        },
    },
}`

// piRoamSandbox is a home with the Pis named, each its data folder alone,
// as one whose user set nothing up has it; a models.json where body has one.
func piRoamSandbox(t *testing.T, body map[string]string, pis ...string) (home string) {
	t.Helper()
	home = syncHome(t)
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".local", "share"))
	for _, n := range pis {
		piRoamAdd(t, home, n, body[n])
	}
	return home
}

func piRoamAdd(t *testing.T, home, name, body string) {
	t.Helper()
	_, data := piRoamRoots(home, runtime.GOOS)
	if err := os.MkdirAll(filepath.Join(data, name), 0o700); err != nil {
		t.Fatal(err)
	}
	if body != "" {
		writeFile(t, piRoamFile(home, name), body)
	}
}

func piRoamFile(home, name string) string {
	config, _ := piRoamRoots(home, runtime.GOOS)
	return filepath.Join(config, name, "models.json")
}

// piRoamNow is Pi Roam as magpie lists it now.
func piRoamNow(t *testing.T) *Agent {
	t.Helper()
	a, err := Find("pi-roam")
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func piRoamSync(t *testing.T) {
	t.Helper()
	if err := piRoamNow(t).Sync(); err != nil {
		t.Fatal(err)
	}
}

func piRoamConnect(t *testing.T) {
	t.Helper()
	if err := piRoamNow(t).Connect(); err != nil {
		t.Fatal(err)
	}
}

func piRoamDisconnect(t *testing.T) {
	t.Helper()
	if err := piRoamNow(t).Disconnect(); err != nil {
		t.Fatal(err)
	}
}

func piRoamHas(home, name string) bool {
	return gjson.GetBytes(jsonc.ToJSON([]byte(readFile(piRoamFile(home, name)))), "providers.magpie.models.0.id").String() != ""
}

// Where Pi Roam keeps its Pis (dist/src/files.js, pi-env's piFoldersOn): no
// variable moves them on macOS, and only the data on Windows.
func TestPiRoamFolders(t *testing.T) {
	home := syncHome(t)
	other := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(other, "c"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(other, "d"))
	t.Setenv("LOCALAPPDATA", filepath.Join(other, "l"))
	dot := filepath.Join(home, ".config", "pi", "server")
	for goos, want := range map[string][2]string{
		"darwin":  {dot, filepath.Join(home, "Library", "Application Support", "Pi", "pis")},
		"windows": {dot, filepath.Join(other, "l", "Pi", "pis")},
		"linux":   {filepath.Join(other, "c", "pi", "server"), filepath.Join(other, "d", "pi", "pis")},
	} {
		if c, d := piRoamRoots(home, goos); c != want[0] || d != want[1] {
			t.Errorf("%s: %s and %s, want %v", goos, c, d, want)
		}
	}
	// a relative one is no folder to Pi Roam
	t.Setenv("XDG_CONFIG_HOME", "c")
	t.Setenv("XDG_DATA_HOME", "d")
	t.Setenv("LOCALAPPDATA", "")
	if c, d := piRoamRoots(home, "linux"); c != dot || d != filepath.Join(home, ".local", "share", "pi", "pis") {
		t.Errorf("linux with relative folders: %s and %s", c, d)
	}
	if _, d := piRoamRoots(home, "windows"); d != filepath.Join(home, "AppData", "Local", "Pi", "pis") {
		t.Errorf("windows without LOCALAPPDATA: %s", d)
	}
	for n, want := range map[string]bool{
		"default": true, "a": true, "0-work_2": true, strings.Repeat("a", 32): true,
		"": false, "-a": false, "_a": false, "Work": false, "a.b": false, "a/b": false, "日": false, strings.Repeat("a", 33): false,
	} {
		if piRoamNamed(n) != want {
			t.Errorf("%q: a Pi's name %v, want %v", n, !want, want)
		}
	}
}

// With no Pi yet, Pi Roam isn't there: nothing is made for it.
func TestPiRoamNotThere(t *testing.T) {
	home := piRoamSandbox(t, nil)
	config, data := piRoamRoots(home, runtime.GOOS)
	a := piRoamNow(t)
	if a.Detected() || a.Wired() {
		t.Fatal("Pi Roam found with no Pi")
	}
	if err := a.Field("provider").Set(magpieID); err == nil {
		t.Fatal("connected with no Pi")
	}
	piRoamSync(t)
	for _, p := range []string{config, data} {
		if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s was made: %v", p, err)
		}
	}
	// a folder that is no Pi's, and a file with a Pi's name
	piRoamAdd(t, home, "Not.A.Pi", "")
	writeFile(t, filepath.Join(data, "file"), "")
	if piRoamNow(t).Detected() {
		t.Fatal("found by a folder that is no Pi's")
	}
	piRoamAdd(t, home, "work", "")
	if a := piRoamNow(t); !a.Detected() || a.Path != piRoamFile(home, "work") {
		t.Fatalf("not found by its Pi, or at %s", a.Path)
	}
}

// Pi Roam (iwege on X: a compatible endpoint added by hand has no models
// there): Connect writes providers.magpie into every Pi's models.json, as
// Pi's is, with the key that names Pi Roam, and nothing else of the file; a
// sync with nothing new writes nothing; Disconnect puts the user's file back
// byte for byte and takes away the one magpie made.
func TestPiRoamConnect(t *testing.T) {
	home := piRoamSandbox(t, map[string]string{"default": piRoamUser}, "work", "default")
	a := piRoamNow(t)
	if a.Name != "Pi Roam" || a.Icon != "pi-roam-color" || !a.ListsModels || !a.MenuLive || !a.Detected() || a.Path != piRoamFile(home, "default") {
		t.Fatalf("%+v", a)
	}
	piRoamConnect(t)
	if a := piRoamNow(t); !a.Wired() || a.Notice() != "" || a.Check() != "" {
		t.Fatalf("connected %v, notice %q, check %q", a.Wired(), a.Notice(), a.Check())
	}
	for _, n := range []string{"default", "work"} {
		raw := jsonc.ToJSON([]byte(readFile(piRoamFile(home, n))))
		e := gjson.GetBytes(raw, "providers.magpie")
		if e.Get("baseUrl").String() != gateway.URL()+"/v1" || e.Get("api").String() != "openai-completions" || e.Get("apiKey").String() != agentKeyAt("pi-roam", gateway.URL()) {
			t.Fatalf("%s: %s", n, e.Raw)
		}
		if m := e.Get("models.0"); m.Get("id").String() != "relay/glm-4.6" || m.Get("contextWindow").Int() != 204800 || m.Get("name").String() == "" {
			t.Fatalf("%s: %s", n, e.Raw)
		}
		if gjson.GetBytes(raw, "@keys").Raw != `["providers"]` {
			t.Fatalf("%s: Pi Roam takes providers alone at the root: %s", n, raw)
		}
	}
	got := readFile(piRoamFile(home, "default"))
	for _, own := range []string{"// my models\n", "/* the box downstairs */", `"apiKey": "ollama-key", // not a secret`, `"models": [ { "id": "qwen", "contextWindow": 32768 }, ],`} {
		if !strings.Contains(got, own) {
			t.Errorf("%q is gone:\n%s", own, got)
		}
	}
	if runtime.GOOS != "windows" {
		// others able to write either has Pi Roam refuse the config
		f := piRoamFile(home, "work")
		for p, want := range map[string]os.FileMode{f: 0o600, filepath.Dir(f): 0o700, piRoamFile(home, "default") + ".before-magpie": 0o600} {
			if fi, err := os.Stat(p); err != nil || fi.Mode().Perm() != want {
				t.Errorf("%s: %v, %v", p, fi.Mode().Perm(), err)
			}
		}
	}

	old := time.Now().Add(-time.Hour).Truncate(time.Second)
	for _, n := range []string{"default", "work"} {
		os.Chtimes(piRoamFile(home, n), old, old)
	}
	piRoamSync(t)
	for _, n := range []string{"default", "work"} {
		if fi, _ := os.Stat(piRoamFile(home, n)); !fi.ModTime().Equal(old) {
			t.Errorf("%s was written with nothing new", n)
		}
	}
	// a model added is in every Pi's list
	if err := provider.Save(provider.Provider{ID: "added", Name: "Added", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"m2"}}); err != nil {
		t.Fatal(err)
	}
	piRoamSync(t)
	for _, n := range []string{"default", "work"} {
		if !strings.Contains(readFile(piRoamFile(home, n)), `"added/m2"`) {
			t.Errorf("%s hasn't the model added", n)
		}
	}

	piRoamDisconnect(t)
	if got := readFile(piRoamFile(home, "default")); got != piRoamUser {
		t.Errorf("the user's file isn't as it was:\n%s", got)
	}
	for _, p := range []string{piRoamFile(home, "work"), piRoamFile(home, "default") + ".before-magpie", piRoamFile(home, "work") + ".before-magpie"} {
		if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s is left: %v", p, err)
		}
	}
	if piRoamNow(t).Wired() {
		t.Error("still connected")
	}
}

// What the user changes in the file while connected stays on Disconnect,
// and a provider of theirs named magpie comes back.
func TestPiRoamKeepsWhatIsTheirs(t *testing.T) {
	const own = `{"providers": {"magpie": {"baseUrl": "http://theirs/v1", "api": "openai-completions", "apiKey": "x", "models": [{"id": "a"}]}}}`
	home := piRoamSandbox(t, map[string]string{"default": own, "work": "{}\n"}, "default", "work", "new")
	if piRoamNow(t).Wired() {
		t.Fatal("a provider of the user's named magpie was taken for magpie's")
	}
	piRoamSync(t)
	if got := readFile(piRoamFile(home, "default")); got != own {
		t.Fatalf("a sync wrote over it: %s", got)
	}
	piRoamConnect(t)
	for _, n := range []string{"default", "work", "new"} {
		f := piRoamFile(home, n)
		s := strings.Replace(readFile(f), `"providers"`, "\"providers\" /* mine */", 1)
		if n == "new" {
			s = strings.Replace(s, `"magpie"`, `"local": {"baseUrl": "http://l/v1", "models": [{"id": "b"}]}, "magpie"`, 1)
		}
		writeFile(t, f, s)
	}
	piRoamDisconnect(t)
	at := func(n, k string) string {
		return gjson.GetBytes(jsonc.ToJSON([]byte(readFile(piRoamFile(home, n)))), k).String()
	}
	if at("default", "providers.magpie.baseUrl") != "http://theirs/v1" || !strings.Contains(readFile(piRoamFile(home, "default")), "/* mine */") {
		t.Errorf("the user's own magpie: %s", readFile(piRoamFile(home, "default")))
	}
	if at("work", "providers.magpie") != "" {
		t.Errorf("work: %s", readFile(piRoamFile(home, "work")))
	}
	if at("new", "providers.local.baseUrl") != "http://l/v1" || at("new", "providers.magpie") != "" {
		t.Errorf("new: %s", readFile(piRoamFile(home, "new")))
	}
}

// A provider of the user's named magpie, with others after it, comes back
// where it stood with its comments: the file is byte for byte as it was
// when nothing else changed it.
func TestPiRoamGivesBackTheirMagpie(t *testing.T) {
	const own = `{
  "providers": {
    // mine, from before
    "magpie": { "baseUrl": "http://theirs/v1", /* the old box */ "apiKey": "x", "models": [ { "id": "a" } ] },
    "ollama": { "baseUrl": "http://localhost:11434/v1", "models": [ { "id": "qwen" } ] }, // last
  },
}`
	home := piRoamSandbox(t, map[string]string{"default": own}, "default")
	piRoamConnect(t)
	if got := readFile(piRoamFile(home, "default")); strings.Contains(got, "http://theirs/v1") || !strings.Contains(got, piRoamKey()) {
		t.Fatalf("connected: %s", got)
	}
	piRoamDisconnect(t)
	if got := readFile(piRoamFile(home, "default")); got != own {
		t.Errorf("not as it was:\n%s", got)
	}
}

// A Pi added later gets magpie on the next sync while Pi Roam is connected,
// and only then; Disconnect takes it out of every one.
func TestPiRoamLaterPi(t *testing.T) {
	home := piRoamSandbox(t, nil, "default")
	none := func(when string, pis ...string) {
		t.Helper()
		for _, n := range pis {
			if _, err := os.Stat(piRoamFile(home, n)); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("%s: %s has a models.json: %s", when, n, readFile(piRoamFile(home, n)))
			}
		}
	}
	piRoamSync(t)
	none("never connected", "default")
	piRoamConnect(t)
	piRoamAdd(t, home, "later", piRoamUser)
	piRoamSync(t)
	if !piRoamHas(home, "later") {
		t.Fatal("the Pi added later hasn't magpie")
	}
	piRoamDisconnect(t)
	none("disconnected", "default")
	if got := readFile(piRoamFile(home, "later")); got != piRoamUser {
		t.Fatalf("later isn't as it was:\n%s", got)
	}
	piRoamAdd(t, home, "third", "")
	piRoamSync(t)
	none("after Disconnect", "default", "third")

	// every Pi it was in gone, and one made anew
	piRoamConnect(t)
	_, data := piRoamRoots(home, runtime.GOOS)
	config, _ := piRoamRoots(home, runtime.GOOS)
	for _, n := range []string{"default", "later", "third"} {
		os.RemoveAll(filepath.Join(data, n))
		os.RemoveAll(filepath.Join(config, n))
	}
	piRoamAdd(t, home, "fresh", "")
	piRoamSync(t)
	if !piRoamHas(home, "fresh") {
		t.Fatal("still connected, and the one Pi there is hasn't magpie")
	}
}

// An entry the user took out of a Pi by hand isn't put back by a sync, and
// with none left Pi Roam is off: a Pi added then gets nothing.
func TestPiRoamTakenOutByHand(t *testing.T) {
	home := piRoamSandbox(t, nil, "default", "work")
	piRoamConnect(t)
	writeFile(t, piRoamFile(home, "work"), "{}\n")
	piRoamSync(t)
	if piRoamHas(home, "work") || !piRoamHas(home, "default") {
		t.Fatal("the entry taken out of work came back, or default's went")
	}
	if !piRoamNow(t).Wired() {
		t.Fatal("default still has it")
	}
	writeFile(t, piRoamFile(home, "default"), "{}\n")
	piRoamAdd(t, home, "later", "")
	piRoamSync(t)
	for _, n := range []string{"default", "work", "later"} {
		if piRoamHas(home, n) {
			t.Errorf("%s got magpie, taken out of every Pi by hand", n)
		}
	}
	if piRoamNow(t).Wired() {
		t.Error("connected with no entry anywhere")
	}
	// the switch puts it in again
	piRoamConnect(t)
	for _, n := range []string{"default", "work", "later"} {
		if !piRoamHas(home, n) {
			t.Errorf("%s hasn't magpie after Connect", n)
		}
	}
}

// piRoamBroken are models.json files that can't be edited: half written, a
// slip, being written, and shapes that hold no provider.
var piRoamBroken = map[string]string{
	"half written":     "{\n  \"providers\": {\n    \"ollama\": {\n      \"baseUrl\": \"http://loc",
	"a slip":           "{\"providers\": {\"ollama\" {}}}\n",
	"empty":            "",
	"blank":            "\n \n",
	"a list":           "[]\n",
	"providers a list": "{\"providers\": []}\n",
}

// A models.json that can't be read is never written, and is said; the other
// Pis are connected all the same.
func TestPiRoamLeavesWhatItCannotRead(t *testing.T) {
	for what, body := range piRoamBroken {
		t.Run(what, func(t *testing.T) {
			home := piRoamSandbox(t, nil, "default")
			bad := piRoamFile(home, "default")
			writeFile(t, bad, body)
			same := func(when string) {
				t.Helper()
				if b, err := os.ReadFile(bad); err != nil || string(b) != body {
					t.Fatalf("%s: it was written: %q, %v", when, b, err)
				}
			}
			err := piRoamNow(t).Connect()
			if err == nil || !strings.Contains(err.Error(), "default/models.json") {
				t.Fatalf("the one Pi can't be read, and Connect says %v", err)
			}
			same("Connect alone")
			if piRoamNow(t).Wired() {
				t.Fatal("connected with nothing written")
			}

			piRoamAdd(t, home, "work", "")
			piRoamConnect(t)
			same("Connect")
			a := piRoamNow(t)
			if !piRoamHas(home, "work") || !a.Wired() {
				t.Fatal("work isn't connected")
			}
			for _, s := range []string{a.Notice(), a.Check()} {
				if !strings.Contains(s, "default/models.json") || !strings.Contains(s, "left it alone") {
					t.Fatalf("not said: %q", s)
				}
				if !slices.ContainsFunc(notices, func(n notice) bool { return n.said(s) }) {
					t.Fatalf("no notice of magpie's: %q", s)
				}
			}
			piRoamSync(t)
			same("a sync")
			// put right, the next sync does what was missed
			writeFile(t, bad, piRoamUser)
			piRoamSync(t)
			if !piRoamHas(home, "default") {
				t.Fatal("put right, default hasn't magpie")
			}
			if s := piRoamNow(t).Notice(); s != "" {
				t.Fatalf("still said: %q", s)
			}
		})
	}
}

// Turned off while a file can't be read: the others are cleaned, that one is
// left and said, Pi Roam is off, and the entry goes once it can be read.
func TestPiRoamOffWithOneUnreadable(t *testing.T) {
	for what, body := range piRoamBroken {
		t.Run(what, func(t *testing.T) {
			home := piRoamSandbox(t, map[string]string{"default": piRoamUser}, "default", "work")
			piRoamConnect(t)
			f := piRoamFile(home, "default")
			wired := readFile(f)
			writeFile(t, f, body)
			if a := piRoamNow(t); !a.Wired() || !strings.Contains(a.Check(), "default/models.json") {
				t.Fatalf("connected %v, check %q", a.Wired(), a.Check())
			}
			piRoamDisconnect(t)
			if got := readFile(f); got != body {
				t.Fatalf("Disconnect wrote it: %q", got)
			}
			if a := piRoamNow(t); a.Wired() || !strings.Contains(a.Notice(), "default/models.json") {
				t.Fatalf("connected %v, notice %q", a.Wired(), a.Notice())
			}
			if _, err := os.Stat(piRoamFile(home, "work")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("work's is left: %v", err)
			}
			piRoamSync(t)
			if got := readFile(f); got != body {
				t.Fatalf("a sync wrote it: %q", got)
			}
			writeFile(t, f, wired) // its writer done
			if piRoamNow(t).Wired() {
				t.Fatal("on its way out, and it reads as connected")
			}
			piRoamSync(t)
			if got := readFile(f); got != piRoamUser {
				t.Fatalf("not as it was:\n%s", got)
			}
			if piRoamHas(home, "work") {
				t.Fatal("work got it back")
			}
		})
	}
}

// Pi Roam turns away an entry with no models: none is written while magpie
// has none for it, and a list that empties leaves what is there.
func TestPiRoamNoModels(t *testing.T) {
	home := piRoamSandbox(t, nil, "default")
	if err := provider.SetHiddenModels("pi-roam", []string{"relay/glm-4.6"}); err != nil {
		t.Fatal(err)
	}
	var none *NoModelsError
	if err := piRoamNow(t).Field("provider").Set(magpieID); !errors.As(err, &none) {
		t.Fatalf("connected with no models: %v", err)
	}
	if _, err := os.Stat(piRoamFile(home, "default")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("a models.json with no models was made")
	}
	if err := provider.SetHiddenModels("pi-roam", nil); err != nil {
		t.Fatal(err)
	}
	piRoamConnect(t)
	was := readFile(piRoamFile(home, "default"))
	if err := provider.SetHiddenModels("pi-roam", []string{"relay/glm-4.6"}); err != nil {
		t.Fatal(err)
	}
	piRoamSync(t)
	if got := readFile(piRoamFile(home, "default")); got != was {
		t.Fatalf("written with no models: %s", got)
	}
}

// What an entry may say is closed (plugins/providers/check-config.ts,
// 1.12.0): a key it doesn't know, or an API that isn't one of its five, has
// the whole entry refused. Gemini is asked on Chat, as Pi's folder does.
func TestPiRoamEntryIsWhatRoamTakes(t *testing.T) {
	ms := []catalog.Model{
		{ID: "a/chat", Name: "Chat", Context: 1000, Output: 100, Images: true, Efforts: []string{"low", "high"}},
		{ID: "a/resp", Name: "Responses", APIs: []string{"responses"}, Efforts: []string{"low", "xhigh"}},
		{ID: "a/claude-opus-5-5", Name: "Messages", APIs: []string{"anthropic"}, Efforts: []string{"low", "max"}},
		{ID: "a/gemini-3.8", Name: "Gemini", APIs: []string{"gemini"}, Interactions: true, Efforts: []string{"low"}},
	}
	b, _ := json.Marshal(piProviderOn(piRoamID, ms, "http://127.0.0.1:1", ""))
	e := gjson.ParseBytes(b)
	provider := []string{"name", "baseUrl", "apiKey", "api", "headers", "compat", "authHeader", "models", "modelOverrides"}
	model := []string{"id", "name", "api", "baseUrl", "reasoning", "thinkingLevelMap", "input", "inputLimits", "cost", "promptCache", "contextWindow", "maxTokens", "headers", "compat"}
	apis := []string{"", "openai-completions", "openai-responses", "anthropic-messages"}
	for k := range e.Map() {
		if !slices.Contains(provider, k) {
			t.Errorf("a provider's %s", k)
		}
	}
	for i, m := range e.Get("models").Array() {
		for k := range m.Map() {
			if !slices.Contains(model, k) {
				t.Errorf("a model's %s: %s", k, m.Raw)
			}
		}
		if !slices.Contains(apis, m.Get("api").String()) {
			t.Errorf("asked on %s: %s", m.Get("api"), m.Raw)
		}
		if ms[i].Efforts != nil && !m.Get("thinkingLevelMap").IsObject() {
			t.Errorf("no thinking levels: %s", m.Raw)
		}
	}
	if m := e.Get("models.0"); m.Get("contextWindow").Int() != 1000 || m.Get("maxTokens").Int() != 100 || m.Get("input.1").String() != "image" {
		t.Errorf("%s", m.Raw)
	}
	if g := e.Get("models.3"); g.Get("api").Exists() || g.Get("baseUrl").Exists() {
		t.Errorf("Gemini isn't asked on Chat: %s", g.Raw)
	}
}

// Its requests say what Pi's do, so the key tells them apart.
func TestPiRoamIsNotPi(t *testing.T) {
	if got := usage.AgentOf("pi-roam/1.12.0"); got != "pi-roam" {
		t.Errorf("pi-roam's own name: %q", got)
	}
	if k := agentKeyAt("pi-roam", gateway.URL()); k == agentKeyAt("pi", gateway.URL()) || !strings.HasSuffix(k, "-pi-roam") {
		t.Errorf("its key is %q", k)
	}
	if !slices.ContainsFunc(Clients(), func(a *Agent) bool { return a.ID == "pi-roam" && a.Name == "Pi Roam" }) {
		t.Error("Pi Roam isn't a client the Usage and Routing views draw")
	}
}
