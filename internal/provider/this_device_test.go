package provider

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/plugin"
)

func thisDeviceHome(t *testing.T) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
}

// A provider whose URLs are all on this computer's loopback answers only
// here, so sync keeps it here (A11enChanne1 on X: a Mac with no local
// model and a Windows PC with Ollama, on one sync). One at a LAN address,
// or with any URL off this computer, syncs as before.
func TestOnThisDevice(t *testing.T) {
	for _, c := range []struct {
		p    Provider
		want bool
	}{
		{Provider{Chat: "http://localhost:11434/v1"}, true},
		{Provider{Chat: "localhost:1234/v1"}, true},
		{Provider{Chat: "http://127.0.0.1:8000/v1"}, true},
		{Provider{Chat: "http://127.1.2.3:9931/v1"}, true},
		{Provider{Chat: "http://[::1]:11234/v1"}, true},
		{Provider{Chat: "http://0.0.0.0:11434/v1"}, true},
		{Provider{Chat: "http://LOCALHOST.:11434/v1"}, true},
		{Provider{Chat: "http://ollama.localhost/v1"}, true},
		{Provider{Anthropic: "http://127.0.0.1:4000", Responses: "http://localhost:4000/v1"}, true},
		{Provider{Chat: "http://192.168.1.20:11434/v1"}, false},
		{Provider{Chat: "http://gpu-box.local:11434/v1"}, false},
		{Provider{Chat: "https://api.example.com/v1"}, false},
		{Provider{Chat: "http://localhost.example.com/v1"}, false},
		{Provider{Chat: "http://127.0.0.1:11434/v1", Anthropic: "https://api.example.com"}, false},
		{Provider{}, false},
		{Provider{Chat: "http://localhost:11434/v1", SyncLocal: true}, false},
		{Provider{Chat: "https://api.example.com/v1", ThisDevice: true}, true},
		{Provider{Chat: "http://localhost:11434/v1", ThisDevice: true, SyncLocal: true}, true},
	} {
		if got := c.p.OnThisDevice(); got != c.want {
			t.Errorf("%+v: OnThisDevice %v, want %v", c.p, got, c.want)
		}
	}
	n := 0
	for _, pr := range presets {
		if pr.Kind != KindLocal || pr.Chat == "" {
			continue
		}
		n++
		if p := (Provider{Chat: pr.Chat, Anthropic: pr.Anthropic, Responses: pr.Responses}); !p.OnThisDevice() {
			t.Errorf("local preset %s at %s isn't kept here", pr.ID, pr.Chat)
		}
	}
	if n < 5 {
		t.Errorf("only %d local presets looked at", n)
	}
}

// Another computer's sync neither replaces nor removes a provider on this
// computer's loopback, and a loopback provider another computer sent (from
// a magpie before this) isn't taken in; one the user syncs all the same
// (SyncLocal) is taken in where none of its id is kept.
func TestMirrorKeepsLoopbackProviders(t *testing.T) {
	thisDeviceHome(t)
	for _, p := range []Provider{
		{ID: "ollama", Name: "Ollama", Chat: "http://localhost:11434/v1", Models: []string{"qwen3"}},
		{ID: "cloud", Name: "Cloud", Chat: "https://api.example.com/v1", Key: "sk-here", Models: []string{"m"}},
	} {
		if err := Save(p); err != nil {
			t.Fatal(err)
		}
	}
	theirs := []Provider{
		{ID: "cloud", Name: "Cloud", Chat: "https://api.example.com/v1", Key: "sk-there", Models: []string{"m"}},
		{ID: "lmstudio", Name: "LM Studio", Chat: "http://127.0.0.1:1234/v1", Models: []string{"x"}},
		{ID: "shared", Name: "Shared", Chat: "http://localhost:4000/v1", Models: []string{"s"}, SyncLocal: true},
		{ID: "ollama", Name: "Their Ollama", Chat: "http://localhost:11434/v1", SyncLocal: true},
	}
	if err := Mirror(theirs, nil); err != nil {
		t.Fatal(err)
	}
	ps, err := Stored()
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Provider{}
	for _, p := range ps {
		got[p.ID] = p
	}
	if p, ok := got["ollama"]; !ok || p.Name != "Ollama" {
		t.Errorf("this computer's Ollama replaced or removed: %+v", ps)
	}
	if _, ok := got["lmstudio"]; ok {
		t.Errorf("another computer's loopback provider taken in: %+v", ps)
	}
	if _, ok := got["shared"]; !ok {
		t.Errorf("a loopback provider synced all the same not taken in: %+v", ps)
	}
	if got["cloud"].Key != "sk-there" {
		t.Errorf("cloud not mirrored: %+v", got["cloud"])
	}
	synced, _ := SyncedOnly(ps, []string{"ollama", "cloud", "shared"})
	var ids []string
	for _, p := range synced {
		ids = append(ids, p.ID)
	}
	if slices.Contains(ids, "ollama") || !slices.Contains(ids, "shared") || !slices.Contains(ids, "cloud") {
		t.Errorf("sent out: %v", ids)
	}
	kept, err := KeptHere()
	if err != nil || !slices.Equal(kept, []string{"ollama"}) {
		t.Errorf("KeptHere = %v, %v", kept, err)
	}
}

// Turning Only on this device off for a loopback provider syncs it
// (SyncLocal), and on again keeps it here.
func TestSetThisDeviceOnLoopback(t *testing.T) {
	thisDeviceHome(t)
	if err := Save(Provider{ID: "ollama", Name: "Ollama", Chat: "http://localhost:11434/v1"}); err != nil {
		t.Fatal(err)
	}
	get := func() Provider {
		p, err := Find("ollama")
		if err != nil {
			t.Fatal(err)
		}
		return *p
	}
	if !ptrTo(get()).OnThisDevice() {
		t.Fatal("a loopback provider isn't kept here")
	}
	if err := SetThisDevice("ollama", false); err != nil {
		t.Fatal(err)
	}
	if p := get(); p.OnThisDevice() || !p.SyncLocal {
		t.Errorf("turned off, still kept here: %+v", p)
	}
	if err := SetThisDevice("ollama", true); err != nil {
		t.Fatal(err)
	}
	if p := get(); !p.OnThisDevice() || p.SyncLocal {
		t.Errorf("turned on, not kept here: %+v", p)
	}
}

// The order another computer sends never names a provider kept here; it
// keeps its place here rather than going to the end.
func TestMirrorOrderKeepsKeptPlace(t *testing.T) {
	thisDeviceHome(t)
	for _, p := range []Provider{
		{ID: "ollama", Name: "Ollama", Chat: "http://localhost:11434/v1"},
		{ID: "a", Name: "A", Chat: "https://a.example.com/v1", Key: "sk"},
		{ID: "lm", Name: "LM", Chat: "http://127.0.0.1:1234/v1"},
		{ID: "b", Name: "B", Chat: "https://b.example.com/v1", Key: "sk"},
	} {
		if err := Save(p); err != nil {
			t.Fatal(err)
		}
	}
	if err := SetOrder([]string{"ollama", "a", "lm", "b"}); err != nil {
		t.Fatal(err)
	}
	if err := MirrorOrder([]string{"b", "a", "new"}); err != nil {
		t.Fatal(err)
	}
	got, err := StoredOrder()
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"ollama", "b", "a", "lm", "new"}; !slices.Equal(got, want) {
		t.Errorf("order %v, want %v", got, want)
	}
}

// Which plugins sync leaves with the providers kept on this computer
// (#7229): the plugin that serves one, by its listing or by the move that
// put a subscription on it, off or on. One the listing says nothing of is
// left too while a kept provider has no plugin known to be its own. A
// provider of the user's own, and one signed in without a plugin, are no
// plugin's.
func TestPluginsKeptHere(t *testing.T) {
	const wb, trae, y = "@magpie-community/opencode-workbuddy-auth", "@magpie-community/opencode-trae-auth", "@me/opencode-y-auth"
	all := []plugin.Provider{{ID: "workbuddy", Spec: wb}, {ID: "trae", Spec: trae}, {ID: "y", Spec: y}}
	for _, c := range []struct {
		name, providers string
		listed          []plugin.Provider
		want            []string
	}{
		{"none kept", `{"id":"trae"},{"id":"y"}`, all, nil},
		{"one served", `{"id":"trae","thisDevice":true}`, all, []string{trae}},
		{"moved, not listed", `{"id":"workbuddy","thisDevice":true}`, nil, []string{wb}},
		{"listing not known", `{"id":"trae","thisDevice":true}`, nil, []string{trae, y}},
		{"its plugin failed to load", `{"id":"trae","thisDevice":true}`, []plugin.Provider{all[0], all[2]}, []string{trae}},
		{"another failed to load", `{"id":"y","thisDevice":true}`, []plugin.Provider{all[0], all[2]}, []string{y}},
		{"the user's own", `{"id":"trae","chat":"https://x.example/v1","thisDevice":true}`, all, nil},
		{"the user's own, nothing listed yet", `{"id":"mine","chat":"https://x.example/v1","thisDevice":true}`, nil, nil},
		{"a built-in's sign-in", `{"id":"claude","thisDevice":true}`, nil, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			thisDeviceHome(t)
			was := plugin.ListInBackground(false)
			t.Cleanup(func() { plugin.ListInBackground(was); plugin.UseCached(nil) })
			for name, body := range map[string]string{
				Path():            `{"providers":[` + c.providers + `]}`,
				plugin.ListPath(): `{"plugins":[{"spec":"` + wb + `"},{"spec":"` + trae + `","off":true},{"spec":"` + y + `"}]}`,
				filepath.Join(filepath.Dir(plugin.ListPath()), "migrations.json"): `{"workbuddy":{"state":"plugin","package":"` + wb + `"}}`,
			} {
				if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(name, []byte(body), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			plugin.UseCached(c.listed)
			got, err := PluginsKeptHere()
			if err != nil || !slices.Equal(got, c.want) {
				t.Errorf("kept %v, %v; want %v", got, err, c.want)
			}
		})
	}
	t.Run("providers.json unreadable", func(t *testing.T) {
		thisDeviceHome(t)
		if err := os.MkdirAll(filepath.Dir(Path()), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(Path(), []byte(`{"providers":[`), 0o600); err != nil {
			t.Fatal(err)
		}
		if got, err := PluginsKeptHere(); err == nil {
			t.Errorf("kept %v from a file that can't be read, want an error", got)
		}
	})
}
