package agent

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/lastgood"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

const unsureSpec = "@example/opencode-acme-auth"

// unsureWays are the ways magpie can't see now what an agent's model is,
// none of them the user taking it away: "magpie can't serve … any more"
// isn't so for any.
var unsureWays = []struct {
	name       string
	ref, other string // the model it is on, and another of the provider's
	// served says the gateway still answers for the model meanwhile
	served bool
	lose   func(t *testing.T)
}{
	// a plugin's provider before its host has answered, or while it is down
	{name: "the plugins never answered yet", ref: "acme/a", other: "acme/b", lose: func(t *testing.T) {
		os.Remove(filepath.Join(settings.Dir(), "plugin-providers.json"))
		plugin.UseCached(nil)
	}},
	{name: "the plugins listed last time, not since", ref: "acme/a", other: "acme/b", served: true, lose: func(*testing.T) { plugin.UseCached(nil) }},
	{name: "the plugin host is down", ref: "acme/a", other: "acme/b", lose: func(t *testing.T) {
		b, err := os.ReadFile(filepath.Join(settings.Dir(), "plugins.json"))
		if err != nil {
			t.Fatal(err)
		}
		h := sha256.Sum256(b)
		writeFile(t, filepath.Join(settings.Dir(), "plugin-loaded.json"), `{"list": "`+hex.EncodeToString(h[:])+`", "plugins": [{"spec": "`+unsureSpec+`", "error": "timed out"}]}`)
		plugin.UseCached([]plugin.Provider{})
	}},
	// a file it is read from half-written
	{name: "half a providers.json", ref: "deepseek/pro", other: "deepseek/flash", lose: halfOf("providers.json")},
	{name: "half a settings.json", ref: "deepseek/pro", other: "deepseek/flash", served: true, lose: halfOf("settings.json")},
	{name: "half a plugins.json", ref: "acme/a", other: "acme/b", lose: halfOf("plugins.json")},
	{name: "half a plugin-providers.json", ref: "acme/a", other: "acme/b", lose: halfOf("plugin-providers.json")},
	{name: "half a plugin-auth.json", ref: "acme/a", other: "acme/b", lose: halfOf("plugin-auth.json")},
	// its account signed out, expired, resting
	{name: "signed out", ref: "acme/a", other: "acme/b", lose: func(t *testing.T) { writeFile(t, plugin.AuthPath(), `{}`) }},
	{name: "expired", ref: "acme/a", other: "acme/b", served: true, lose: func(t *testing.T) {
		writeFile(t, plugin.AuthPath(), `{"acme": {"type": "oauth", "access": "x", "refresh": "r", "expires": 1}}`)
	}},
	{name: "resting", ref: "deepseek/pro", other: "deepseek/flash", served: true, lose: func(t *testing.T) {
		p, err := provider.Find("deepseek")
		if err != nil {
			t.Fatal(err)
		}
		// as the gateway keeps it (gateway/rest_store.go)
		k := p.RestKey(p.KeyList()[0])
		writeFile(t, filepath.Join(settings.Dir(), "rests.json"), `{`+strconv.Quote(k)+`: {"why": "credit", "by": "credit", "status": 402, "failures": 3, "key": `+strconv.Quote(k)+`, "until": "`+time.Now().Add(24*time.Hour).Format(time.RFC3339)+`"}}`)
	}},
}

// halfOf cuts a file of magpie's in the middle, as one being written, with
// no good copy of it kept.
func halfOf(name string) func(t *testing.T) {
	return func(t *testing.T) {
		t.Helper()
		p := filepath.Join(settings.Dir(), name)
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		os.Remove(lastgood.Bak(p))
		writeFile(t, p, string(b[:len(b)/2]))
		plugin.UseCached(nil)
	}
}

// unsurePlugin gives the home a plugin that is on and signed in, serving
// acme/a and acme/b; no plugin is asked for anything.
func unsurePlugin(t *testing.T) {
	t.Helper()
	was := plugin.ListInBackground(false)
	t.Cleanup(func() { plugin.ListInBackground(was) })
	dir := settings.Dir()
	writeFile(t, filepath.Join(dir, "settings.json"), `{"theme": "dark", "disabledModels": ["deepseek/none"]}`)
	writeFile(t, filepath.Join(dir, "plugins.json"), `{"plugins": [{"spec": "`+unsureSpec+`"}]}`)
	writeFile(t, plugin.AuthPath(), `{"acme": {"type": "api", "key": "k"}}`)
	writeFile(t, filepath.Join(dir, "plugin-providers.json"), `[{"id": "acme", "spec": "`+unsureSpec+`", "name": "Acme", "methods": [{"type": "api", "label": "API key"}], "models": [{"id": "a", "name": "Acme A"}, {"id": "b", "name": "Acme B"}]}]`)
	plugin.UseCached(nil)
	t.Cleanup(func() { plugin.UseCached(nil) })
	unsureForget()
	t.Cleanup(unsureForget)
}

// unsureForget drops what is kept for up to a minute about models.
func unsureForget() {
	provider.ForgetAccounts()
	builtModels.Lock()
	builtModels.m = nil
	builtModels.Unlock()
	for _, s := range []*stampedRefs{&magpieRefs, &refusedRefs} {
		s.mu.Lock()
		s.of = nil
		s.mu.Unlock()
	}
}

// unsureEntry is the entry the config at file has for ref, as written but
// for a JSON one's spaces, "" for none; and what goes right before a line
// of the user's own in it.
func unsureEntry(t *testing.T, a *Agent, file, ref string) (entry, before string) {
	t.Helper()
	q := strconv.Quote("magpie/" + ref)
	tables := map[string]string{"atomcode": "models.", "grok": "model.", "kigi": "model.", "kimi": "models."}
	switch {
	case a.ID == "droid":
		gjson.Get(readFile(file), "customModels").ForEach(func(_, m gjson.Result) bool {
			if m.Get("id").String() == droidID+ref {
				entry += m.Get("@ugly").Raw
			}
			return true
		})
		return entry, `"id": "` + droidID + ref + `",`
	case a.ID == "agy":
		m, err := agyCustom(file)
		if err != nil {
			t.Fatal(err)
		}
		return gjson.GetBytes(m["magpie/"+ref], "@ugly").Raw, q + ": {"
	case a.ID == "penguin":
		s, err := edit.TOMLArrayEntry(file, "models", edit.KV{Path: "provider", Value: "magpie"}, edit.KV{Path: "model_id", Value: ref})
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(s), "\nmodel_id = " + strconv.Quote(ref)
	case tables[a.ID] != "":
		name := tables[a.ID] + q
		kvs, err := edit.TOMLTableKeys(file, name)
		if err != nil {
			t.Fatal(err)
		}
		for _, kv := range kvs {
			raw, _ := kv.Value.(edit.Raw)
			entry += kv.Path + " = " + string(raw) + "\n"
		}
		return entry, "[" + name + "]"
	}
	t.Fatalf("where %s keeps its models isn't known here", a.ID)
	return "", ""
}

// eachUnsureAgent runs f for Droid and each of goneAgents, in a home of its
// own with the plugin, on deepseek/pro through magpie.
func eachUnsureAgent(t *testing.T, f func(t *testing.T, a *Agent, file, bare string)) {
	t.Run("Droid", func(t *testing.T) {
		a, path := droidOn(t)
		unsurePlugin(t)
		f(t, a, path, `{"sessionDefaultSettings": {"model": "custom:magpie/deepseek/pro"}}`)
	})
	eachGoneAgent(t, func(t *testing.T, a *Agent, file, bare string) {
		unsurePlugin(t)
		f(t, a, file, bare)
	})
}

// While magpie can't tell whether an agent's model is still served, the
// model's entry stays in the agent's config as it is, with what the user
// wrote in it, nothing is said about it, and the model can still be set.
func TestDefaultMagpieCantTellAboutStays(t *testing.T) {
	for _, w := range unsureWays {
		t.Run(w.name, func(t *testing.T) {
			eachUnsureAgent(t, func(t *testing.T, a *Agent, file, bare string) {
				must := func(err error) {
					t.Helper()
					if err != nil {
						t.Fatal(err)
					}
				}
				on := func(ref string) string {
					t.Helper()
					goneOn(t, a, ref)
					if d := a.Drift(); d != nil {
						t.Fatalf("drift on %s: %+v", ref, *d)
					}
					e, _ := unsureEntry(t, a, file, ref)
					if e == "" {
						t.Fatalf("no entry for %s in\n%s", ref, readFile(file))
					}
					return e
				}
				must(a.Apply("model", "magpie/"+w.other))
				other := on(w.other)
				must(a.Apply("model", "magpie/"+w.ref))
				was := on(w.ref)

				// all of magpie's own files, to put back
				kept := map[string]string{}
				es, err := os.ReadDir(settings.Dir())
				must(err)
				for _, e := range es {
					if !e.IsDir() {
						kept[e.Name()] = readFile(filepath.Join(settings.Dir(), e.Name()))
					}
				}
				w.lose(t)
				unsureForget()
				if _, served := provider.ServedFor(a.ListsFor(), w.ref); served != w.served {
					t.Fatalf("%s served: %v", w.ref, served)
				}
				if !w.served {
					_, before := unsureEntry(t, a, file, w.ref)
					body := readFile(file)
					line := "\nmine = 1"
					if strings.HasPrefix(strings.TrimSpace(body), "{") {
						line = "\n\"mine\": 1,"
					}
					if strings.Count(body, before) != 1 {
						t.Fatalf("%q isn't once in\n%s", before, body)
					}
					writeFile(t, file, strings.Replace(body, before, before+line, 1))
					if was = on(w.ref); !strings.Contains(was, "mine") {
						t.Fatalf("the user's own line isn't in the entry:\n%s", was)
					}
				}

				must(a.Sync())
				if got := on(w.ref); got != was {
					t.Errorf("the entry after a sync:\n%s\nwas:\n%s", got, was)
				}
				once := readFile(file)
				must(a.Sync())
				if got := readFile(file); got != once {
					t.Errorf("a second sync wrote:\n%s\nwas:\n%s", got, once)
				}
				must(a.Apply("model", "magpie/"+w.ref))
				if got := on(w.ref); got != was {
					t.Errorf("the entry after setting it again:\n%s\nwas:\n%s", got, was)
				}

				// another of that provider's, which has no entry by now
				must(a.Apply("model", "magpie/"+w.other))
				on(w.other)
				// a config with nothing of magpie's left in it but the model
				writeFile(t, file, strings.ReplaceAll(bare, "deepseek/pro", w.ref))
				if d := a.Drift(); d == nil || d.Unserved || !strings.Contains(d.Detail, "is gone, so it no longer reaches magpie") {
					t.Errorf("drift with no entry: %+v", d)
				}
				must(a.Reapply())
				on(w.ref)

				// magpie sees it again
				for name, body := range kept {
					writeFile(t, filepath.Join(settings.Dir(), name), body)
				}
				if _, ok := kept["rests.json"]; !ok {
					os.Remove(filepath.Join(settings.Dir(), "rests.json"))
				}
				plugin.UseCached(nil)
				unsureForget()
				must(a.Apply("model", "magpie/"+w.other))
				must(a.Sync())
				if got := on(w.other); got != other {
					t.Errorf("the entry once it is seen again:\n%s\nat first:\n%s", got, other)
				}
			})
		})
	}
}

// A sync while the plugin host is down leaves Droid's list in its order,
// the entry of the model Droid starts on where it was.
func TestDroidUnsureDefaultKeepsItsPlace(t *testing.T) {
	a, path := droidOn(t)
	unsurePlugin(t)
	if err := a.Apply("model", "magpie/acme/a"); err != nil {
		t.Fatal(err)
	}
	_, before, _ := droidFile(t, path)
	for _, w := range unsureWays {
		if w.name == "the plugin host is down" {
			w.lose(t)
		}
	}
	unsureForget()
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	droidDefaultHasEntry(t, a, path, "acme/a")
	_, order, _ := droidFile(t, path)
	want := slices.DeleteFunc(slices.Clone(before), func(id string) bool { return id == droidID+"acme/b" })
	if len(want) != len(before)-1 || !slices.Equal(order, want) {
		t.Errorf("order: %v, was %v", order, before)
	}
}
