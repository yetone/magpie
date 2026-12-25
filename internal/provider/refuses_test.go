package provider

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/lastgood"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/settings"
)

const refusesSpec = "@example/opencode-acme-auth"

// refusesHome is a home with a provider of the user's own (oc), one of a
// plugin's (acme) and a signed-in account's (codex), each serving a model,
// and groups of them. The plugins were asked before this magpie started
// and not since, and nothing here asks them.
func refusesHome(t *testing.T) (home string) {
	t.Helper()
	home = signIn(t)
	stopPluginHost()
	was := plugin.ListInBackground(false)
	t.Cleanup(func() { plugin.ListInBackground(was) })
	plugin.UseCached(nil)
	t.Cleanup(func() { plugin.UseCached(nil) })
	listOC(t, catalog.Model{ID: "glm-5"}, catalog.Model{ID: "left"})
	saveOC(t, Provider{Models: []string{"glm-5"}})
	for _, g := range []Group{
		{ID: "own", Name: "Own", Members: []string{"oc/glm-5"}},
		{ID: "mixed", Name: "Mixed", Members: []string{"oc/glm-5", "acme/a"}},
	} {
		if err := SaveGroup(g); err != nil {
			t.Fatal(err)
		}
	}
	refusesWrite(t, "plugins.json", map[string]any{"plugins": []map[string]any{{"spec": refusesSpec}}})
	refusesWrite(t, "plugin-auth.json", map[string]any{"acme": map[string]any{"type": "api", "key": "k"}})
	refusesWrite(t, "plugin-providers.json", []plugin.Provider{{ID: "acme", Spec: refusesSpec, Name: "Acme",
		Methods: []plugin.Method{{Type: "api", Label: "API key"}},
		Models:  listedModels(t, `[{"id": "a", "name": "A"}]`)}})
	ForgetAccounts()
	t.Cleanup(ForgetAccounts)
	for _, ref := range []string{"oc/glm-5", "acme/a", "codex/gpt-5.5", "group/own", "group/mixed"} {
		if _, ok := ServedFor("droid", ref); !ok || Refuses("droid", ref) {
			t.Fatalf("%s isn't served to begin with", ref)
		}
	}
	return home
}

// refusesWrite writes a file of magpie's: v as JSON, or as it is when it
// is a string.
func refusesWrite(t *testing.T, name string, v any) {
	t.Helper()
	b, isText := v.(string)
	if !isText {
		j, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		b = string(j)
	}
	if err := os.WriteFile(filepath.Join(settings.Dir(), name), []byte(b), 0o600); err != nil {
		t.Fatal(err)
	}
}

// refusesHalf cuts a file of magpie's in the middle, as one being written,
// with no good copy of it kept.
func refusesHalf(t *testing.T, name string) {
	t.Helper()
	p := filepath.Join(settings.Dir(), name)
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	os.Remove(lastgood.Bak(p))
	refusesWrite(t, name, string(b[:len(b)/2]))
}

// refusesLoads notes how the plugin's last load went, for the plugins.json
// there is.
func refusesLoads(t *testing.T, of plugin.Loaded) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(settings.Dir(), "plugins.json"))
	if err != nil {
		t.Fatal(err)
	}
	h := sha256.Sum256(b)
	of.Spec = refusesSpec
	refusesWrite(t, "plugin-loaded.json", map[string]any{"list": hex.EncodeToString(h[:]), "plugins": []plugin.Loaded{of}})
}

// A model whose provider magpie can't see right now isn't one the gateway
// is known to refuse: an agent on it keeps its entry, and isn't told that
// magpie can't serve it any more.
func TestRefusesNothingItCantTell(t *testing.T) {
	// what magpie has no trace of is not known to be the user's either
	// (Has): a plugin never listed, or whose list is lost
	unseen := map[string][]string{
		"plugins never listed":                                          {"acme/a"},
		"the plugin serves nothing, not asked since":                    {"acme/a"},
		"the plugin didn't load":                                        {"acme/a"},
		"half a plugin-providers.json":                                  {"acme/a"},
		"a provider of a name no plugin had, the plugins not asked yet": {"new/a"},
	}
	for name, c := range map[string]struct {
		refs []string
		do   func(t *testing.T, home string)
	}{
		// a plugin's provider while its host is starting, down or restarting
		"plugins listed before this start, not since": {[]string{"acme/a", "group/mixed"}, func(*testing.T, string) {}},
		"plugins never listed": {[]string{"acme/a", "auto/a", "group/mixed"}, func(t *testing.T, _ string) {
			os.Remove(filepath.Join(settings.Dir(), "plugin-providers.json"))
		}},
		"the plugin serves nothing, not asked since": {[]string{"acme/a"}, func(t *testing.T, _ string) {
			refusesWrite(t, "plugin-providers.json", []plugin.Provider{})
		}},
		"the plugin didn't load": {[]string{"acme/a", "auto/a"}, func(t *testing.T, _ string) {
			refusesLoads(t, plugin.Loaded{Error: "timed out"})
			plugin.UseCached([]plugin.Provider{})
		}},
		"the plugin loaded and its provider didn't answer": {[]string{"acme/a", "auto/a"}, func(t *testing.T, _ string) {
			refusesLoads(t, plugin.Loaded{Provides: []string{"acme"}})
			plugin.UseCached([]plugin.Provider{})
		}},
		"the plugin lists no model": {[]string{"acme/a"}, func(t *testing.T, _ string) {
			plugin.UseCached([]plugin.Provider{{ID: "acme", Spec: refusesSpec, Name: "Acme", Methods: []plugin.Method{{Type: "api"}}}})
		}},
		// a file these are read from unreadable, or half-written
		"half a providers.json": {[]string{"oc/glm-5", "auto/glm-5", "oc/left", "acme/a", "codex/gpt-5.5", "group/own", "group/mixed"}, func(t *testing.T, _ string) {
			refusesHalf(t, "providers.json")
		}},
		"half a settings.json": {[]string{"oc/glm-5", "acme/a", "codex/gpt-5.5", "group/own", "group/mixed"}, func(t *testing.T, _ string) {
			if err := DisableModels("oc/left"); err != nil {
				t.Fatal(err)
			}
			refusesHalf(t, "settings.json")
		}},
		"half a plugins.json": {[]string{"acme/a", "auto/a", "group/mixed", "oc/glm-5"}, func(t *testing.T, _ string) {
			refusesHalf(t, "plugins.json")
		}},
		"half a plugin-providers.json": {[]string{"acme/a", "auto/a", "group/mixed"}, func(t *testing.T, _ string) {
			refusesHalf(t, "plugin-providers.json")
		}},
		"half a plugin-auth.json": {[]string{"acme/a", "auto/a", "group/mixed"}, func(t *testing.T, _ string) {
			refusesHalf(t, "plugin-auth.json")
		}},
		"a provider of a name no plugin had, the plugins not asked yet": {[]string{"new/a"}, func(*testing.T, string) {}},
		// accounts signed out, expired, resting; a key missing
		"the plugin's account signed out": {[]string{"acme/a", "auto/a"}, func(t *testing.T, _ string) {
			refusesWrite(t, "plugin-auth.json", map[string]any{})
		}},
		"the plugin's account expired": {[]string{"acme/a"}, func(t *testing.T, _ string) {
			refusesWrite(t, "plugin-auth.json", map[string]any{"acme": map[string]any{"type": "oauth", "access": "x", "refresh": "r", "expires": 1}})
		}},
		"the subscription's account signed out": {[]string{"codex/gpt-5.5", "auto/gpt-5.5"}, func(t *testing.T, home string) {
			refusesLoads(t, plugin.Loaded{Provides: []string{"acme"}})
			if err := catalog.SaveLive("codex", "", []catalog.Model{{ID: "gpt-5.5"}}); err != nil {
				t.Fatal(err)
			}
			os.Remove(filepath.Join(home, ".codex", "auth.json"))
			os.Remove(filepath.Join(settings.Dir(), "logins.json"))
		}},
		"the subscription's account expired": {[]string{"codex/gpt-5.5"}, func(t *testing.T, home string) {
			at := filepath.Join(home, ".codex", "auth.json")
			writeFile(t, at, map[string]any{"auth_mode": "chatgpt", "tokens": map[string]any{
				"id_token":      fakeJWT(map[string]any{"email": "me@example.com", "https://api.openai.com/auth": map[string]any{"chatgpt_plan_type": "pro", "chatgpt_account_id": "acct-1"}}),
				"access_token":  fakeJWT(map[string]any{"exp": float64(1)}),
				"refresh_token": "", "account_id": "acct-1"}})
		}},
		"the only key out of credit": {[]string{"oc/glm-5", "group/own"}, func(t *testing.T, _ string) {
			// as the gateway keeps it (gateway/rest_store.go)
			p, err := Find("oc")
			if err != nil {
				t.Fatal(err)
			}
			k := p.RestKey(p.KeyList()[0])
			refusesWrite(t, "rests.json", map[string]any{k: map[string]any{"why": "credit", "by": "credit", "status": 402, "failures": 3, "until": time.Now().Add(24 * time.Hour), "key": k}})
		}},
		"the key taken out": {[]string{"oc/glm-5", "auto/glm-5", "group/own"}, func(t *testing.T, _ string) {
			refusesLoads(t, plugin.Loaded{Provides: []string{"acme"}})
			b, err := os.ReadFile(Path())
			if err != nil {
				t.Fatal(err)
			}
			out := regexp.MustCompile(`"key": *"[^"]+"`).ReplaceAllString(string(b), `"key": ""`)
			if out == string(b) {
				t.Fatalf("no key in %s", b)
			}
			refusesWrite(t, "providers.json", out)
		}},
		"the provider off for an hour": {[]string{"oc/glm-5", "auto/glm-5", "group/own"}, func(t *testing.T, _ string) {
			refusesLoads(t, plugin.Loaded{Provides: []string{"acme"}})
			if err := SetOffFor("oc", time.Now().Add(time.Hour)); err != nil {
				t.Fatal(err)
			}
		}},
		"kept to another agent, its fallback's plugin not heard from": {[]string{"oc/glm-5", "group/mixed"}, func(t *testing.T, _ string) {
			saveOC(t, Provider{Models: []string{"glm-5"}, Fallback: []string{"acme/a"}})
			if err := SetOnlyAgents("oc", []string{"claude"}); err != nil {
				t.Fatal(err)
			}
			os.Remove(filepath.Join(settings.Dir(), "plugin-providers.json"))
		}},
		// a list that is short for a while takes picks out (Delisted)
		"the only pick off the list": {[]string{"oc/glm-5", "auto/glm-5", "group/own"}, func(t *testing.T, _ string) {
			refusesLoads(t, plugin.Loaded{Provides: []string{"acme"}})
			listOC(t, catalog.Model{ID: "left"})
			if _, err := dropGonePicks("oc", map[string]bool{"glm-5": true, "left": true}, map[string]bool{"left": true}); err != nil {
				t.Fatal(err)
			}
		}},
		"a pick off the list and on it again": {[]string{"oc/glm-5"}, func(t *testing.T, _ string) {
			listOC(t, catalog.Model{ID: "glm-5"}, catalog.Model{ID: "left"})
			saveOC(t, Provider{Models: []string{"glm-5", "left"}})
			if _, err := dropGonePicks("oc", map[string]bool{"glm-5": true, "left": true}, map[string]bool{"left": true}); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(name, func(t *testing.T) {
			home := refusesHome(t)
			c.do(t, home)
			ForgetAccounts()
			for _, ref := range c.refs {
				_, served := ServedFor("droid", ref)
				t.Logf("%s: served %v", ref, served)
				if Refuses("droid", ref) {
					t.Errorf("%s: known to be refused", ref)
				}
				if has, want := Has(ref), !slices.Contains(unseen[name], ref); has != want {
					t.Errorf("%s: one of the user's %v, want %v", ref, has, want)
				}
			}
		})
	}
}

// Whether a value is one of the user's in magpie is the same with its
// provider on and with it away: the models it offers, and one it doesn't
// list (typed in the agent), are; what an agent has of its own by a name no
// provider of magpie's has isn't, though a plugin not heard from yet might.
func TestHasSameWithItsProviderAway(t *testing.T) {
	refusesHome(t)
	for _, away := range []bool{false, true} {
		if away {
			if err := SetOffFor("oc", time.Now().Add(time.Hour)); err != nil {
				t.Fatal(err)
			}
		}
		ForgetAccounts()
		if _, _, ok := Resolve("oc/glm-5"); ok == away {
			t.Fatalf("away %v: oc/glm-5 served %v", away, ok)
		}
		for id, want := range map[string]bool{
			"oc/glm-5": true, "oc/glm-5[1m]": true, "oc/typed": true, "group/own": true,
			"z-ai/glm-5": false, "anthropic/claude-sonnet-4-6": false, "openrouter/x": false,
			"group/none": false, "oc": false, "": false,
		} {
			if Has(id) != want {
				t.Errorf("away %v: %q one of the user's %v, want %v", away, id, !want, want)
			}
		}
	}
}

// What the user took away or turned off is refused, and known to be.
func TestRefusesWhatTheUserTookAway(t *testing.T) {
	must := func(t *testing.T, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for name, c := range map[string]struct {
		refs []string
		do   func(t *testing.T)
	}{
		"the provider removed": {[]string{"oc/glm-5", "auto/glm-5", "group/own"}, func(t *testing.T) { must(t, Delete("oc")) }},
		"the provider off":     {[]string{"oc/glm-5", "auto/glm-5", "group/own"}, func(t *testing.T) { must(t, SetOff("oc", true)) }},
		"the provider kept to another agent": {[]string{"oc/glm-5", "oc/not-listed", "auto/glm-5", "group/own"}, func(t *testing.T) {
			must(t, SetOnlyAgents("oc", []string{"claude"}))
		}},
		"kept to another agent, its fallback too": {[]string{"oc/glm-5", "acme/a", "group/own", "group/mixed"}, func(t *testing.T) {
			saveOC(t, Provider{Models: []string{"glm-5"}, Fallback: []string{"acme/a"}})
			must(t, SetOnlyAgents("oc", []string{"claude"}))
			must(t, SetOnlyAgents("acme", []string{"claude"}))
		}},
		// a routing group's members' fallbacks are not followed
		"the group's models kept to another agent, with a fallback": {[]string{"group/own"}, func(t *testing.T) {
			saveOC(t, Provider{Models: []string{"glm-5"}, Fallback: []string{"acme/a"}})
			must(t, SetOnlyAgents("oc", []string{"claude"}))
		}},
		"the model turned off":   {[]string{"oc/glm-5", "auto/glm-5", "group/own"}, func(t *testing.T) { must(t, DisableModels("oc/glm-5")) }},
		"the model never ticked": {[]string{"oc/left"}, func(*testing.T) {}},
		"none of its models":     {[]string{"oc/glm-5"}, func(t *testing.T) { saveOC(t, Provider{NoModels: true}) }},
		"the group removed":      {[]string{"group/own"}, func(t *testing.T) { must(t, DeleteGroup("own")) }},
		"no such group":          {[]string{"group/never", "auto/never"}, func(*testing.T) {}},
		"no such provider":       {[]string{"never/glm-5"}, func(t *testing.T) { refusesWrite(t, "plugins.json", map[string]any{"plugins": []any{}}) }},
		"the plugin removed":     {[]string{"acme/a", "auto/a"}, func(t *testing.T) { refusesWrite(t, "plugins.json", map[string]any{"plugins": []any{}}) }},
		"the plugin off": {[]string{"acme/a"}, func(t *testing.T) {
			refusesWrite(t, "plugins.json", map[string]any{"plugins": []map[string]any{{"spec": refusesSpec, "off": true}}})
		}},
		"the plugin's model off":  {[]string{"acme/a", "auto/a"}, func(t *testing.T) { must(t, DisableModels("acme/a")) }},
		"the subscription hidden": {[]string{"codex/gpt-5.5", "auto/gpt-5.5"}, func(t *testing.T) { must(t, Delete("codex")) }},
		"the plugin serves another now": {[]string{"acme/a"}, func(t *testing.T) {
			refusesLoads(t, plugin.Loaded{Provides: []string{"other"}})
			plugin.UseCached([]plugin.Provider{{ID: "other", Spec: refusesSpec, Name: "Other"}})
		}},
	} {
		t.Run(name, func(t *testing.T) {
			refusesHome(t)
			// the plugin was asked, and it serves acme alone
			refusesLoads(t, plugin.Loaded{Provides: []string{"acme"}})
			c.do(t)
			ForgetAccounts()
			for _, ref := range c.refs {
				if e, ok := ServedFor("droid", ref); ok {
					t.Errorf("%s: served as %s", ref, e.ID)
				}
				if !Refuses("droid", ref) {
					t.Errorf("%s: not known to be refused", ref)
				}
				if _, _, ok := Resolve(ref); !ok && Has(ref) {
					t.Errorf("%s: still one of the user's", ref)
				}
			}
		})
	}
}
