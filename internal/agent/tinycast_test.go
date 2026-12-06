package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// tinycastUser is Tinycast's aiConnections as its Settings › AI ›
// Providers writes them (AISettingsStore.persistConnections, Swift's
// JSONEncoder: compact, "/" escaped, a nil option left out): an Ollama on
// this computer, and OpenAI with the levels it declared for a model.
const tinycastUser = `[{"id":"6F1D2A0B-3C4E-4F5A-9B8C-7D6E5F4A3B2C","name":"Ollama","provider":"openAICompatible","baseURL":"http:\/\/localhost:11434\/v1","models":["llama3.2"],"visionModels":[]},` +
	`{"id":"0B8F3E2D-1A6C-4E7B-8D9F-2C4A6E8B0D1F","name":"","provider":"openAI","baseURL":"https:\/\/api.openai.com\/v1","models":["gpt-5"],"visionModels":[],"reasoningOptions":{"gpt-5":{"efforts":["default","minimal","low","medium","high","none"],"defaultEffort":"default"}}}]`

// tinycastUserPick is its aiDefaultModel on the user's Ollama.
const tinycastUserPick = `{"api":{"connection":"6F1D2A0B-3C4E-4F5A-9B8C-7D6E5F4A3B2C","model":"llama3.2"}}`

// tinycastFake is Tinycast's defaults domain for a test: what is read, and
// how many writes changed it.
type tinycastFake struct {
	p      tinycastPrefs
	writes int
	plist  string
}

// tinycastStore puts a fake defaults domain in place of Tinycast's until
// the test ends. A write dates the domain's file now, as defaults does.
func tinycastStore(t *testing.T, home, list, pick string) *tinycastFake {
	t.Helper()
	f := &tinycastFake{plist: tinycastPlist(home)}
	if list != "" {
		f.p.list = []byte(list)
	}
	if pick != "" {
		f.p.pick = []byte(pick)
	}
	os.MkdirAll(filepath.Dir(f.plist), 0o755)
	read, write := tinycastRead, tinycastWrite
	t.Cleanup(func() { tinycastRead, tinycastWrite = read, write })
	tinycastRead = func(string) (tinycastPrefs, error) {
		return tinycastPrefs{list: slices.Clone(f.p.list), pick: slices.Clone(f.p.pick), aiOn: f.p.aiOn}, nil
	}
	tinycastWrite = func(was tinycastPrefs, list []byte, unpick bool) error {
		if string(was.list) != string(f.p.list) {
			t.Errorf("written over connections that changed since they were read")
		}
		changed := (list == nil) != (f.p.list == nil) || string(list) != string(f.p.list)
		if changed || unpick && f.p.pick != nil {
			f.writes++
			os.WriteFile(f.plist, []byte("bplist"), 0o600)
		}
		f.p.list = slices.Clone(list)
		if unpick {
			f.p.pick = nil
		}
		return nil
	}
	return f
}

// tinycastDecode reads list as Tinycast's JSONDecoder().decode([AIConnection])
// does, all or nothing: every connection needs each field that isn't an
// option, of its type. It gives magpie's connection and its raw keys.
func tinycastDecode(t *testing.T, list []byte) (c tinycastConnection, raw map[string]json.RawMessage) {
	t.Helper()
	var conns []map[string]json.RawMessage
	if err := json.Unmarshal(list, &conns); err != nil {
		t.Fatalf("not a list Tinycast reads (%v):\n%s", err, list)
	}
	uuid := regexp.MustCompile(`^"[0-9A-Fa-f]{8}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{12}"$`)
	found := false
	for _, e := range conns {
		var one struct {
			ID           string
			Name         string
			Provider     string
			BaseURL      string
			Models       []string
			VisionModels []string
		}
		for _, k := range []string{"id", "name", "provider", "baseURL", "models", "visionModels"} {
			if _, ok := e[k]; !ok {
				t.Fatalf("a connection without %s, which empties Tinycast's list:\n%s", k, list)
			}
		}
		b, _ := json.Marshal(e)
		if err := json.Unmarshal(b, &one); err != nil || !uuid.Match(e["id"]) || one.Models == nil || one.VisionModels == nil {
			t.Fatalf("a connection Tinycast can't decode (%v):\n%s", err, b)
		}
		if one.Provider != "openAICompatible" && one.Provider != "openAI" && one.Provider != "anthropic" && one.Provider != "gemini" && one.Provider != "openRouter" {
			t.Fatalf("provider %q is no AIProviderKind", one.Provider)
		}
		if strings.EqualFold(one.ID, tinycastID) {
			json.Unmarshal(b, &c)
			raw, found = e, true
		}
	}
	if !found {
		t.Fatalf("no magpie connection in %s", list)
	}
	return c, raw
}

// Tinycast lists the API connections of its defaults domain in its AI
// chat's model picker. magpie adds one, keyless at the loopback address
// that names Tinycast, with the models picked for it; the user's stay
// byte for byte, nothing is written when nothing changed, the user's name
// for magpie's stays through a sync, and off gives back the list it found
// and the user's own default pick.
func TestTinycastProvider(t *testing.T) {
	home := syncHome(t)
	if err := provider.Save(provider.Provider{ID: "deepseek", Name: "DeepSeek", Chat: "https://api.deepseek.com/v1", Key: "k", Models: []string{"pro", "flash"}}); err != nil {
		t.Fatal(err)
	}
	fake := tinycastStore(t, home, tinycastUser, tinycastUserPick)

	a := tinycast(home)
	if !slices.ContainsFunc(All(), func(x *Agent) bool { return x.ID == "tinycast" && x.Name == "Tinycast" }) {
		t.Fatal("Tinycast is not among the agents")
	}
	if a.Path != filepath.Join(home, "Library", "Preferences", "com.abueammar.tinycast.plist") {
		t.Fatalf("path %s", a.Path)
	}
	f := a.Field("provider")
	if f.Get() != "" {
		t.Fatalf("get: %q", f.Get())
	}
	if err := f.Set(magpieID); err != nil {
		t.Fatal(err)
	}
	if f.Get() != magpieID || fake.writes != 1 {
		t.Fatalf("get after set: %q, %d writes", f.Get(), fake.writes)
	}
	list := fake.p.list
	c, raw := tinycastDecode(t, list)
	var want []string
	for _, m := range magpieModels("tinycast") {
		want = append(want, m.ID)
	}
	if len(want) < 2 || !slices.Equal(c.Models, want) {
		t.Errorf("models %v, want %v", c.Models, want)
	}
	gw := gateway.AgentURL(gateway.URL(), "tinycast") + "/v1"
	if c.ID != tinycastID || c.Name != "magpie" || c.Provider != "openAICompatible" || c.BaseURL != gw || string(raw["visionModels"]) != "[]" {
		t.Errorf("connection: %s", list)
	}
	// Tinycast asks for no key only at a loopback host
	if !strings.HasPrefix(c.BaseURL, "http://127.0.0.1:") && !strings.HasPrefix(c.BaseURL, "http://localhost:") {
		t.Errorf("not a loopback address, which needs a key in Tinycast: %s", c.BaseURL)
	}
	for _, k := range []string{"apiKey", "key", "headers"} {
		if _, ok := raw[k]; ok {
			t.Errorf("%s in the connection: %s", k, list)
		}
	}
	if !strings.HasPrefix(string(list), tinycastUser[:len(tinycastUser)-1]+`,{"id":"`+tinycastID+`",`) || !strings.HasSuffix(string(list), "}]") {
		t.Errorf("the user's connections changed:\n%s\n%s", tinycastUser, list)
	}
	if string(fake.p.pick) != tinycastUserPick {
		t.Errorf("the user's pick changed: %s", fake.p.pick)
	}

	// nothing changed: nothing written
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if err := f.Set(magpieID); err != nil {
		t.Fatal(err)
	}
	if fake.writes != 1 || string(fake.p.list) != string(list) {
		t.Errorf("rewritten with nothing changed (%d writes):\n%s\n%s", fake.writes, list, fake.p.list)
	}

	// Tinycast's Settings saved magpie's connection again (renamed, "/"
	// escaped, a model gone): a sync keeps the name and puts the model back
	s := string(list)
	at := strings.Index(s, `{"id":"`+tinycastID+`"`)
	mine := strings.Replace(s[at:], `"name":"magpie"`, `"name":"My magpie"`, 1)
	mine = strings.Replace(mine, `"baseURL":"`+gw+`"`, `"baseURL":"`+strings.ReplaceAll(gw, "/", `\/`)+`"`, 1)
	mine = strings.Replace(mine, `"models":["`+want[0]+`",`, `"models":[`, 1)
	if !strings.Contains(mine, "My magpie") || !strings.Contains(mine, `http:\/\/`) || strings.Contains(mine, `"models":["`+want[0]) {
		t.Fatalf("fixture: %s", mine)
	}
	fake.p.list = []byte(s[:at] + mine)
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	c, _ = tinycastDecode(t, fake.p.list)
	if c.Name != "My magpie" || !slices.Equal(c.Models, want) || c.BaseURL != gw {
		t.Errorf("after sync: %s", fake.p.list)
	}
	// only the models were set again: the escaped address, the same, stays
	n := fake.writes
	if !strings.Contains(string(fake.p.list), `"baseURL":"`+strings.ReplaceAll(gw, "/", `\/`)+`"`) {
		t.Errorf("an address the same as magpie's rewritten: %s", fake.p.list)
	}
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if fake.writes != n {
		t.Errorf("a sync over Swift's spelling of the same connection wrote: %s", fake.p.list)
	}

	// picked in Tinycast, then off: magpie's connection and the pick go,
	// and the list is the one it found
	fake.p.pick = []byte(`{"api":{"connection":"` + tinycastID + `","model":"` + want[0] + `","effort":"default"}}`)
	if err := f.Set(""); err != nil {
		t.Fatal(err)
	}
	if f.Get() != "" || fake.p.pick != nil || string(fake.p.list) != tinycastUser {
		t.Errorf("after off: get %q, pick %s\n%s", f.Get(), fake.p.pick, fake.p.list)
	}
	// on then off with the user's own pick: it stays
	fake.p.pick = []byte(tinycastUserPick)
	if err := f.Set(magpieID); err != nil {
		t.Fatal(err)
	}
	if err := f.Set(""); err != nil {
		t.Fatal(err)
	}
	if string(fake.p.list) != tinycastUser || string(fake.p.pick) != tinycastUserPick {
		t.Errorf("on then off: pick %s\n%s", fake.p.pick, fake.p.list)
	}
	// a sync with no connection writes none
	n = fake.writes
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if fake.writes != n || string(fake.p.list) != tinycastUser {
		t.Errorf("a sync off wrote: %s", fake.p.list)
	}
}

// With no connections (Tinycast at its defaults), magpie's is the list,
// and off takes the key out again.
func TestTinycastMakesItsList(t *testing.T) {
	home := syncHome(t)
	fake := tinycastStore(t, home, "", "")
	f := tinycast(home).Field("provider")
	if err := f.Set(magpieID); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(fake.p.list), `[{"id":"`+tinycastID+`",`) || !strings.HasSuffix(string(fake.p.list), `}]`) {
		t.Errorf("made: %s", fake.p.list)
	}
	tinycastDecode(t, fake.p.list)
	if f.Get() != magpieID {
		t.Fatalf("get: %q", f.Get())
	}
	if err := f.Set(""); err != nil {
		t.Fatal(err)
	}
	if fake.p.list != nil || f.Get() != "" {
		t.Errorf("after off: %s", fake.p.list)
	}
}

// magpie writes nothing into connections Tinycast wouldn't read as its
// list.
func TestTinycastLeavesAlone(t *testing.T) {
	home := syncHome(t)
	fake := tinycastStore(t, home, "", "")
	f := tinycast(home).Field("provider")
	for _, list := range []string{`{"connections":[]}`, `[1]`, `[{"id":"x"},"y"]`, `[{"id":`} {
		fake.p.list = []byte(list)
		if err := f.Set(magpieID); err == nil {
			t.Errorf("%s: no error", list)
		}
		if err := f.Set(""); err == nil {
			t.Errorf("%s: off gave no error", list)
		}
		if string(fake.p.list) != list || fake.writes != 0 {
			t.Errorf("%s: written as %s", list, fake.p.list)
		}
	}
}

// A model that reasons gets the levels it has on Tinycast's ladder, as
// Tinycast's declareLevels writes them for a gateway; one with none on
// it gets none, and Tinycast offers its own default/none switch.
func TestTinycastLevels(t *testing.T) {
	for _, c := range []struct {
		efforts []string
		want    []string
	}{
		{nil, nil},
		{[]string{"none"}, nil},
		{[]string{"high", "low", "medium"}, []string{"default", "low", "medium", "high", "none"}},
		{[]string{"max", "xhigh", "minimal", "auto"}, []string{"default", "minimal", "xhigh", "max", "none"}},
	} {
		r, ok := tinycastLevels(c.efforts)
		if ok != (c.want != nil) || !slices.Equal(r.Efforts, c.want) || ok && r.DefaultEffort != "default" {
			t.Errorf("%v: %v %v, want %v", c.efforts, r, ok, c.want)
		}
	}
}

// A sync keeps the levels the user set in Tinycast for one of magpie's
// models, adds magpie's for a model that has none there, and drops those
// of a model magpie no longer lists; levels written in another key order
// are the same.
func TestTinycastKeepsUsersLevels(t *testing.T) {
	want := tinycastConnection{ID: tinycastID, Name: "magpie", Provider: "openAICompatible", BaseURL: "http://127.0.0.1:3425/agent/tinycast/v1",
		Models: []string{"a", "b"}, VisionModels: []string{},
		ReasoningOptions: map[string]tinycastReasoning{
			"a": {Efforts: []string{"default", "low", "high", "none"}, DefaultEffort: "default"},
			"b": {Efforts: []string{"default", "medium", "none"}, DefaultEffort: "default"},
		}}
	list, err := tinycastWire(nil, want)
	if err != nil {
		t.Fatal(err)
	}
	c, _ := tinycastDecode(t, list)
	if len(c.ReasoningOptions) != 2 || !slices.Equal(c.ReasoningOptions["a"].Efforts, want.ReasoningOptions["a"].Efforts) {
		t.Fatalf("levels: %s", list)
	}
	// the user narrowed a's levels in Tinycast, and Swift wrote the
	// dictionary in another order with a stale model in it
	user := `[{"id":"` + tinycastID + `","name":"magpie","provider":"openAICompatible","baseURL":"http:\/\/127.0.0.1:3425\/agent\/tinycast\/v1","models":["a","b"],"visionModels":[],` +
		`"reasoningOptions":{"gone":{"efforts":["default","low","none"],"defaultEffort":"default"},"a":{"efforts":["default","high","none"],"defaultEffort":"default"}}}]`
	want.Models = []string{"a", "b"}
	out, err := tinycastWire([]byte(user), want)
	if err != nil {
		t.Fatal(err)
	}
	c, _ = tinycastDecode(t, out)
	if !slices.Equal(c.ReasoningOptions["a"].Efforts, []string{"default", "high", "none"}) || len(c.ReasoningOptions["b"].Efforts) != 3 || len(c.ReasoningOptions) != 2 {
		t.Errorf("after sync: %s", out)
	}
	// the same levels in Swift's order: nothing to write
	same := `[{"id":"` + tinycastID + `","name":"magpie","provider":"openAICompatible","baseURL":"http:\/\/127.0.0.1:3425\/agent\/tinycast\/v1","models":["a","b"],"visionModels":[],` +
		`"reasoningOptions":{"b":{"efforts":["default","medium","none"],"defaultEffort":"default"},"a":{"efforts":["default","high","none"],"defaultEffort":"default"}}}]`
	if out, err := tinycastWire([]byte(same), want); err != nil || string(out) != same {
		t.Errorf("the same connection rewritten (%v):\n%s\n%s", err, same, out)
	}
}

// What `defaults export com.abueammar.tinycast -` prints is read for the
// connections, the pick and the AI switch of the top dictionary, not a
// key of the same name in one under it.
func TestTinycastParse(t *testing.T) {
	out := "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<plist version=\"1.0\">\n<dict>\n" +
		"\t<key>aiDefaultModel</key>\n\t<data>\n\teyJhcGkiOnt9fQ==\n\t</data>\n" +
		"\t<key>aiEnabled</key>\n\t<true/>\n" +
		"\t<key>other</key>\n\t<dict>\n\t\t<key>aiConnections</key>\n\t\t<data>W10=</data>\n\t\t<key>aiEnabled</key>\n\t\t<false/>\n\t</dict>\n" +
		"\t<key>aiConnections</key>\n\t<data>\n\tW3siaWQiOiJh\n\tIn1d\n\t</data>\n</dict>\n</plist>\n"
	p, err := tinycastParse([]byte(out))
	if err != nil {
		t.Fatal(err)
	}
	if string(p.list) != `[{"id":"a"}]` || string(p.pick) != `{"api":{}}` || !p.aiOn {
		t.Errorf("parsed %q %q %v", p.list, p.pick, p.aiOn)
	}
	if p, err := tinycastParse([]byte("<plist version=\"1.0\">\n<dict>\n\t<key>aiEnabled</key>\n\t<false/>\n</dict>\n</plist>\n")); err != nil || p.list != nil || p.pick != nil || p.aiOn {
		t.Errorf("AI off, no connections: %q %q %v %v", p.list, p.pick, p.aiOn, err)
	}
}

// AI is off in Tinycast until the user turns it on, and nothing of
// magpie's shows until then: the row says so while magpie is connected.
func TestTinycastSaysAIOff(t *testing.T) {
	home := syncHome(t)
	fake := tinycastStore(t, home, "", "")
	a := tinycast(home)
	if a.Notice() != "" {
		t.Errorf("a notice before connecting: %q", a.Notice())
	}
	if err := a.Field("provider").Set(magpieID); err != nil {
		t.Fatal(err)
	}
	if a.Notice() != noticeTinycastAIOff.String() {
		t.Errorf("AI off: %q", a.Notice())
	}
	fake.p.aiOn = true
	if a.Notice() != "" {
		t.Errorf("AI on: %q", a.Notice())
	}
}

// Tinycast reads its connections at start, so while a copy that started
// before magpie's change runs, the row offers a Restart; Tinycast's own
// writes to the rest of its domain are no change of magpie's.
func TestTinycastRestart(t *testing.T) {
	home := restartSandbox(t)
	fake := tinycastStore(t, home, tinycastUser, "")
	apps := filepath.Join(home, "Applications")
	bundle := macApp(t, apps, "Tinycast.app", "com.abueammar.tinycast", "Tinycast")
	restartOnMac = true
	appFolders = func() []string { return []string{apps} }
	start := time.Now().Add(-time.Hour)
	running = func(pat string) []runningProc {
		var out []runningProc
		for _, cmd := range []string{bundle + "/Contents/MacOS/Tinycast", bundle + "/Contents/MacOS/Tinycast --role=settings"} {
			if regexp.MustCompile(pat).MatchString(cmd) {
				out = append(out, runningProc{time.Since(start), cmd})
			}
		}
		return out
	}
	a := tinycast(home)
	if a.AppBehind() != nil {
		t.Fatal("a Restart before magpie changed anything")
	}
	if err := a.Field("provider").Set(magpieID); err != nil {
		t.Fatal(err)
	}
	if a.AppBehind() == nil {
		t.Fatal("no Restart for Tinycast started before magpie added its connection")
	}
	// restarted: it started after the change, then wrote its own settings
	start = time.Now().Add(-time.Second)
	later := time.Now().Add(time.Minute)
	os.Chtimes(fake.plist, later, later)
	if got := a.AppBehind(); got != nil {
		t.Fatalf("Tinycast's own write read as magpie's change: behind since %v", got.Since)
	}
}

// A defaults domain is the account's whatever HOME says, so no test may
// reach Tinycast's: magpie's own reader and writer refuse under test.
func TestTinycastDefaultsIsolated(t *testing.T) {
	if _, err := tinycastRead(filepath.Join(t.TempDir(), "com.abueammar.tinycast.plist")); err == nil {
		t.Error("Tinycast's defaults were read in a test")
	}
	if err := tinycastWrite(tinycastPrefs{}, []byte(`[]`), true); err == nil {
		t.Error("Tinycast's defaults were written in a test")
	}
}

// Tinycast's requests are counted as its own: by the address magpie gives
// it, and by its User-Agent.
func TestTinycastNamedInUsage(t *testing.T) {
	if !usage.IsAgent("tinycast") || usage.AgentName("tinycast") != "Tinycast" {
		t.Errorf("tinycast known %v as %q", usage.IsAgent("tinycast"), usage.AgentName("tinycast"))
	}
	if !strings.Contains(tinycastConnectionFor("http://127.0.0.1:3425").BaseURL, gateway.AgentPath+"tinycast/") {
		t.Error("the address doesn't name Tinycast")
	}
}
