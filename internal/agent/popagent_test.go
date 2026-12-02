package agent

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// popAgentUser is PopAgent 1.0.10's providers' document as its Providers
// page saved it for a custom provider of the user's: JSONEncoder's compact
// output, the key in the Keychain (authKind apiKey).
const popAgentUser = `{"instances":[{"sourceID":"custom","id":"32B6B73E-D0FF-49FE-AFC0-C0348755DA16","supportsThinking":false,"modelAliases":{},"thinkingSupport":"automatic","isEnabled":true,"modelIDs":["deepseek-chat"],"authKind":"apiKey","createdAt":817883700.416643,"baseURL":"https://api.deepseek.com/v1","imageSupport":"automatic","displayName":"DeepSeek"}],"version":1}`

// popAgentFake is PopAgent's defaults domain for a test: what is read, and
// how many writes changed it.
type popAgentFake struct {
	p      popAgentPrefs
	writes int
}

// popAgentStore puts a fake defaults domain in place of PopAgent's, and
// PopAgent not running, until the test ends.
func popAgentStore(t *testing.T, doc, pick string) *popAgentFake {
	t.Helper()
	f := &popAgentFake{}
	if doc != "" {
		f.p.doc = []byte(doc)
	}
	f.p.pick = pick
	read, write, running, now := popAgentRead, popAgentWrite, popAgentRunning, popAgentNow
	t.Cleanup(func() { popAgentRead, popAgentWrite, popAgentRunning, popAgentNow = read, write, running, now })
	popAgentRead = func(string) (popAgentPrefs, error) {
		return popAgentPrefs{doc: slices.Clone(f.p.doc), pick: f.p.pick}, nil
	}
	popAgentWrite = func(was popAgentPrefs, doc []byte, unpick bool) error {
		if string(was.doc) != string(f.p.doc) {
			t.Errorf("written over a document that changed since it was read")
		}
		if (doc == nil) != (f.p.doc == nil) || string(doc) != string(f.p.doc) || unpick && f.p.pick != "" {
			f.writes++
		}
		f.p.doc = slices.Clone(doc)
		if unpick {
			f.p.pick = ""
		}
		return nil
	}
	popAgentRunning = func() bool { return false }
	popAgentNow = func() float64 { return 818000000.5 }
	return f
}

// popAgentMagpie is magpie's instance in doc, as PopAgent decodes one.
func popAgentMagpie(t *testing.T, doc []byte) (e popAgentInstance, raw map[string]json.RawMessage) {
	t.Helper()
	var d struct {
		Instances []json.RawMessage `json:"instances"`
		Version   int               `json:"version"`
	}
	if err := json.Unmarshal(doc, &d); err != nil || d.Version != 1 {
		t.Fatalf("not a document PopAgent reads (%v):\n%s", err, doc)
	}
	for _, in := range d.Instances {
		var id struct{ ID string }
		json.Unmarshal(in, &id)
		if id.ID == popAgentID {
			json.Unmarshal(in, &e)
			json.Unmarshal(in, &raw)
			return e, raw
		}
	}
	t.Fatalf("no magpie instance in %s", doc)
	return
}

// PopAgent lists the custom providers of its defaults document in its model
// picker. magpie adds one, keyless at the address that names PopAgent,
// with the models picked for it; the user's providers stay byte for byte,
// nothing is written when nothing changed, the user's name, on/off and
// aliases stay through a sync, and off gives back the document it found.
func TestPopAgentProvider(t *testing.T) {
	home := syncHome(t)
	if err := provider.Save(provider.Provider{ID: "deepseek", Name: "DeepSeek", Chat: "https://api.deepseek.com/v1", Key: "k", Models: []string{"pro", "flash"}}); err != nil {
		t.Fatal(err)
	}
	fake := popAgentStore(t, popAgentUser, "custom-32b6b73e-d0ff-49fe-afc0-c0348755da16")

	a := popAgent(home)
	if !slices.ContainsFunc(All(), func(x *Agent) bool { return x.ID == "popagent" && x.Name == "PopAgent" }) {
		t.Fatal("PopAgent is not among the agents")
	}
	if a.Path != filepath.Join(home, "Library", "Preferences", "ai.popagent.app.plist") {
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
	doc := fake.p.doc
	e, raw := popAgentMagpie(t, doc)
	var want []string
	for _, m := range magpieModels("popagent") {
		want = append(want, m.ID)
	}
	if len(want) < 2 || !slices.Equal(e.ModelIDs, want) {
		t.Errorf("models %v, want %v", e.ModelIDs, want)
	}
	if e.SourceID != "custom" || e.BaseURL != gateway.AgentURL(gateway.URL(), "popagent")+"/v1" || e.AuthKind != "none" ||
		e.DisplayName != "magpie" || !e.IsEnabled || e.CreatedAt != 818000000.5 || e.ThinkingSupport != "automatic" ||
		e.ImageSupport != "automatic" || string(raw["modelAliases"]) != "{}" {
		t.Errorf("instance: %s", doc)
	}
	if _, ok := raw["apiKey"]; ok {
		t.Errorf("a key in the document: %s", doc)
	}
	// the user's provider as it was, magpie's after it
	if !strings.HasPrefix(string(doc), popAgentUser[:strings.Index(popAgentUser, `],"version"`)]+`,{"sourceID":"custom","id":"`+popAgentID+`",`) ||
		!strings.HasSuffix(string(doc), `}],"version":1}`) {
		t.Errorf("the document around magpie's instance changed:\n%s\n%s", popAgentUser, doc)
	}
	if fake.p.pick != "custom-32b6b73e-d0ff-49fe-afc0-c0348755da16" {
		t.Errorf("the user's pick changed: %q", fake.p.pick)
	}

	// nothing changed: nothing written
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if err := f.Set(magpieID); err != nil {
		t.Fatal(err)
	}
	if fake.writes != 1 || string(fake.p.doc) != string(doc) {
		t.Errorf("rewritten with nothing changed (%d writes):\n%s\n%s", fake.writes, doc, fake.p.doc)
	}

	// renamed, turned off and given an alias in PopAgent, a model gone
	// from the list: a sync keeps the user's and puts the model back
	s := string(doc)
	at := strings.Index(s, `{"sourceID":"custom","id":"`+popAgentID+`"`)
	mine := strings.Replace(s[at:], `"displayName":"magpie"`, `"displayName":"My magpie"`, 1)
	mine = strings.Replace(mine, `"isEnabled":true`, `"isEnabled":false`, 1)
	mine = strings.Replace(mine, `"modelAliases":{}`, `"modelAliases":{"`+want[0]+`":"fast"}`, 1)
	mine = strings.Replace(mine, `"modelIDs":["`+want[0]+`",`, `"modelIDs":[`, 1)
	if strings.Count(mine, "My magpie") != 1 || strings.Contains(mine, `"modelIDs":["`+want[0]) || !strings.Contains(mine, `"isEnabled":false`) {
		t.Fatalf("fixture: %s", mine)
	}
	fake.p.doc = []byte(s[:at] + mine)
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	e, raw = popAgentMagpie(t, fake.p.doc)
	if e.DisplayName != "My magpie" || e.IsEnabled || e.ModelAliases[want[0]] != "fast" {
		t.Errorf("the user's name, off and aliases not kept: %s", fake.p.doc)
	}
	if !slices.Equal(e.ModelIDs, want) || string(raw["modifiedAt"]) != "818000000.5" || e.CreatedAt != 818000000.5 {
		t.Errorf("after sync: %s", fake.p.doc)
	}

	// picked in PopAgent, then off: magpie's instance and the pick go, and
	// the document is the one it found
	fake.p.pick = popAgentPick
	if err := f.Set(""); err != nil {
		t.Fatal(err)
	}
	if f.Get() != "" || fake.p.pick != "" || string(fake.p.doc) != popAgentUser {
		t.Errorf("after off: get %q, pick %q\n%s", f.Get(), fake.p.pick, fake.p.doc)
	}
	// on then off with the user's own pick: it stays
	fake.p.pick = "custom-32b6b73e-d0ff-49fe-afc0-c0348755da16"
	if err := f.Set(magpieID); err != nil {
		t.Fatal(err)
	}
	if err := f.Set(""); err != nil {
		t.Fatal(err)
	}
	if string(fake.p.doc) != popAgentUser || fake.p.pick != "custom-32b6b73e-d0ff-49fe-afc0-c0348755da16" {
		t.Errorf("on then off: pick %q\n%s", fake.p.pick, fake.p.doc)
	}
	// a sync with no instance writes none
	n := fake.writes
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if fake.writes != n || string(fake.p.doc) != popAgentUser {
		t.Errorf("a sync off wrote: %s", fake.p.doc)
	}
}

// With no providers' document (PopAgent at its defaults), magpie's is made
// with its instance alone, as PopAgent writes one for its first custom
// provider, and off takes it out again.
func TestPopAgentMakesItsDocument(t *testing.T) {
	home := syncHome(t)
	fake := popAgentStore(t, "", "")
	f := popAgent(home).Field("provider")
	if err := f.Set(magpieID); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(fake.p.doc), `{"instances":[{"sourceID":"custom","id":"`+popAgentID+`",`) || !strings.HasSuffix(string(fake.p.doc), `}],"version":1}`) {
		t.Errorf("made: %s", fake.p.doc)
	}
	popAgentMagpie(t, fake.p.doc)
	if f.Get() != magpieID {
		t.Fatalf("get: %q", f.Get())
	}
	if err := f.Set(""); err != nil {
		t.Fatal(err)
	}
	if fake.p.doc != nil || f.Get() != "" {
		t.Errorf("after off: %s", fake.p.doc)
	}
}

// magpie writes nothing while PopAgent runs, which would write its own over
// it, nor into a document PopAgent wouldn't read as its providers.
func TestPopAgentLeavesAlone(t *testing.T) {
	home := syncHome(t)
	fake := popAgentStore(t, popAgentUser, "")
	f := popAgent(home).Field("provider")
	popAgentRunning = func() bool { return true }
	if err := f.Set(magpieID); err != errPopAgentRunning {
		t.Errorf("set while running: %v", err)
	}
	popAgentRunning = func() bool { return false }
	if fake.writes != 0 || string(fake.p.doc) != popAgentUser {
		t.Fatalf("written while running: %s", fake.p.doc)
	}
	for _, doc := range []string{`{"instances":[],"version":2}`, `{"instances":{},"version":1}`, `[1]`, `{"instances":[`} {
		fake.p.doc = []byte(doc)
		if err := f.Set(magpieID); err == nil {
			t.Errorf("%s: no error", doc)
		}
		if err := f.Set(""); err == nil {
			t.Errorf("%s: off gave no error", doc)
		}
		if string(fake.p.doc) != doc || fake.writes != 0 {
			t.Errorf("%s: written as %s", doc, fake.p.doc)
		}
	}
}

// What `defaults export ai.popagent.app -` prints is read for the
// document and the pick of the top dictionary, not a key of the same name
// in one under it.
func TestPopAgentParse(t *testing.T) {
	out := "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<plist version=\"1.0\">\n<dict>\n" +
		"\t<key>other</key>\n\t<dict>\n\t\t<key>provider</key>\n\t\t<string>nested</string>\n\t\t<key>providerSettings.document</key>\n\t\t<data>e30=</data>\n\t</dict>\n" +
		"\t<key>provider</key>\n\t<string>custom-a&amp;b</string>\n" +
		"\t<key>providerSettings.document</key>\n\t<data>\n\teyJpbnN0YW5jZXMiOltd\n\tLCJ2ZXJzaW9uIjoxfQ==\n\t</data>\n</dict>\n</plist>\n"
	p, err := popAgentParse([]byte(out))
	if err != nil {
		t.Fatal(err)
	}
	if string(p.doc) != `{"instances":[],"version":1}` || p.pick != "custom-a&b" {
		t.Errorf("parsed %q %q", p.doc, p.pick)
	}
	if p, err := popAgentParse([]byte("<plist version=\"1.0\">\n<dict/>\n</plist>\n")); err != nil || p.doc != nil || p.pick != "" {
		t.Errorf("an empty domain: %q %q %v", p.doc, p.pick, err)
	}
}

// A defaults domain is the account's whatever HOME says, so no test may
// reach PopAgent's: magpie's own reader and writer refuse under test.
func TestPopAgentDefaultsIsolated(t *testing.T) {
	if _, err := popAgentRead(filepath.Join(t.TempDir(), "ai.popagent.app.plist")); err == nil {
		t.Error("PopAgent's defaults were read in a test")
	}
	if err := popAgentWrite(popAgentPrefs{}, []byte(`{"instances":[],"version":1}`), true); err == nil {
		t.Error("PopAgent's defaults were written in a test")
	}
}

// PopAgent's requests are counted as its own: by the address magpie gives
// it, and by its User-Agent.
func TestPopAgentNamedInUsage(t *testing.T) {
	if !usage.IsAgent("popagent") || usage.AgentName("popagent") != "PopAgent" {
		t.Errorf("popagent known %v as %q", usage.IsAgent("popagent"), usage.AgentName("popagent"))
	}
	if !strings.Contains(popAgentInstanceFor("http://127.0.0.1:3425").BaseURL, gateway.AgentPath+"popagent/") {
		t.Error("the address doesn't name PopAgent")
	}
}
