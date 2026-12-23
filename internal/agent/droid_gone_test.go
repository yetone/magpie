package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tidwall/jsonc"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
)

// "Droid's custom model custom:… (settings.json) is gone, so it no longer
// reaches magpie": Droid's default names one of magpie's models with no
// entry for it in customModels. These are ways into that state found while
// looking at VIDDsys39's report of it on X, whose own case wasn't
// reproduced, and out of it.

// droidDefaultHasEntry checks that Droid starts on ref, that ref has its
// entry in customModels on the gateway, that the user's own model is first
// as it was, and that magpie says nothing is wrong.
func droidDefaultHasEntry(t *testing.T, a *Agent, path, ref string) {
	t.Helper()
	ms, order, f := droidFile(t, path)
	sd, _ := f["sessionDefaultSettings"].(map[string]any)
	if sd["model"] != droidID+ref {
		t.Fatalf("Droid starts on %v, want %s", sd["model"], droidID+ref)
	}
	e := ms[droidID+ref]
	if e == nil {
		t.Fatalf("no entry for the model Droid starts on, %s: %v", droidID+ref, order)
	}
	if e["model"] != ref || e["baseUrl"] != gatewayV1() || e["apiKey"] != gateway.Token || e["provider"] != "generic-chat-completion-api" {
		t.Errorf("the default's entry: %v", e)
	}
	if n := len(slices.DeleteFunc(slices.Clone(order), func(id string) bool { return id != droidID+ref })); n != 1 {
		t.Errorf("%s is there %d times: %v", ref, n, order)
	}
	if order[0] != "custom:Kimi-K2-[Groq]-0" || ms[order[0]]["apiKey"] != "${GROQ_API_KEY}" {
		t.Errorf("the user's own model: %v", order)
	}
	if d := a.Drift(); d != nil {
		t.Errorf("drift: %+v", *d)
	}
}

// droidOn is a Droid with the user's own model and Factory default, put
// on deepseek/pro through magpie.
func droidOn(t *testing.T) (a *Agent, path string) {
	t.Helper()
	_, path = droidHome(t)
	if err := os.WriteFile(path, []byte(droidUser), 0o644); err != nil {
		t.Fatal(err)
	}
	a = droid(os.Getenv("HOME"))
	if err := a.Apply("model", "magpie/deepseek/pro"); err != nil {
		t.Fatal(err)
	}
	droidDefaultHasEntry(t, a, path, "deepseek/pro")
	return a, path
}

// deepseekLists has the test's DeepSeek list these models, as its
// /models answered.
func deepseekLists(t *testing.T, models ...string) {
	t.Helper()
	ms := make([]catalog.Model, 0, len(models))
	for _, id := range models {
		ms = append(ms, catalog.Model{ID: id})
	}
	if err := catalog.SaveLive("deepseek", "http://127.0.0.1:1/v1", ms); err != nil {
		t.Fatal(err)
	}
}

// deepseekServing is the test's DeepSeek with these models exposed.
func deepseekServing(t *testing.T, models ...string) {
	t.Helper()
	if err := provider.Save(provider.Provider{ID: "deepseek", Name: "DeepSeek", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: models}); err != nil {
		t.Fatal(err)
	}
}

// Droid's default leaves its list while the gateway still answers it: a
// model its provider doesn't list, taken off the ones added by hand, or
// one unchecked for Droid. A sync took its entry out, and "Apply again"
// wrote the list without it again.
func TestDroidDefaultKeepsItsEntryOffTheList(t *testing.T) {
	for name, leave := range map[string]func(t *testing.T){
		"listed nowhere any more": func(t *testing.T) { deepseekServing(t, "flash") },
		"unchecked for Droid": func(t *testing.T) {
			if err := provider.SetHiddenModels("droid", []string{"deepseek/pro"}); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			a, path := droidOn(t)
			leave(t)
			SyncCatalog()
			if err := a.Sync(); err != nil {
				t.Fatal(err)
			}
			droidDefaultHasEntry(t, a, path, "deepseek/pro")
			_, order, _ := droidFile(t, path)
			if err := a.Sync(); err != nil {
				t.Fatal(err)
			}
			if _, again, _ := droidFile(t, path); !slices.Equal(again, order) {
				t.Errorf("a second sync moved entries: %v then %v", order, again)
			}
			// a config an older magpie left without it
			droidDropEntry(t, path, droidID+"deepseek/pro")
			if d := a.Drift(); d == nil || d.Kind != "unwired" {
				t.Fatalf("drift with no entry: %+v", d)
			}
			if err := a.Reapply(); err != nil {
				t.Fatal(err)
			}
			droidDefaultHasEntry(t, a, path, "deepseek/pro")
			// a model that isn't the default leaves with the list
			if err := a.Apply("model", "magpie/deepseek/flash"); err != nil {
				t.Fatal(err)
			}
			if ms, order, _ := droidFile(t, path); ms[droidID+"deepseek/pro"] != nil {
				t.Errorf("deepseek/pro still there, off the list and not the default: %v", order)
			}
		})
	}
}

// droidDropEntry takes one entry out of customModels.
func droidDropEntry(t *testing.T, path, id string) {
	t.Helper()
	ms, _, _ := droidFile(t, path)
	if ms[id] == nil {
		t.Fatalf("no %s to take out", id)
	}
	b := readFile(path)
	at := strings.Index(b, `"id": "`+id+`"`)
	if at < 0 {
		at = strings.Index(b, `"id":"`+id+`"`)
	}
	if at < 0 {
		t.Fatalf("no %s in\n%s", id, b)
	}
	from := strings.LastIndex(b[:at], "{")
	to := at + strings.Index(b[at:], "}") + 1
	rest := strings.TrimLeft(b[to:], " \n")
	head := strings.TrimRight(b[:from], " \n")
	if r, ok := strings.CutPrefix(rest, ","); ok {
		rest = r
	} else {
		head = strings.TrimSuffix(head, ",")
	}
	if err := os.WriteFile(path, []byte(head+rest), 0o644); err != nil {
		t.Fatal(err)
	}
	if ms, order, _ := droidFile(t, path); ms[id] != nil {
		t.Fatalf("still there: %v", order)
	}
}

// A model the gateway answers though no list has it, picked by name (the
// CLI, a profile, a config copied from another computer), was made the
// default with no entry: gone the moment it was set.
func TestDroidModelOffTheListGetsItsEntry(t *testing.T) {
	a, path := droidOn(t)
	if err := a.Apply("model", "magpie/deepseek/brand-new"); err != nil {
		t.Fatal(err)
	}
	droidDefaultHasEntry(t, a, path, "deepseek/brand-new")
}

// Disconnected and connected again, Droid is put back on the model it was
// on. With that model off the list by then, it was "gone" right after
// every connect.
func TestDroidConnectedAgainOnAModelOffTheList(t *testing.T) {
	a, path := droidOn(t)
	if err := a.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if got := a.Values()["model"]; got != "claude-opus-4-7" {
		t.Fatalf("disconnected, Droid starts on %q", got)
	}
	deepseekServing(t, "flash")
	SyncCatalog()
	c, err := a.ConnectHow()
	if err != nil {
		t.Fatal(err)
	}
	if c.How != "again" {
		t.Errorf("connected %q", c.How)
	}
	droidDefaultHasEntry(t, a, path, "deepseek/pro")
}

// With no entry of magpie's left at all, the default still on one of its
// models, a sync did nothing: the config never healed. A sync while the
// list was empty for a moment, or a program that wrote its own
// customModels over droid's, leaves it so.
func TestDroidSyncPutsBackEveryEntry(t *testing.T) {
	a, path := droidOn(t)
	f := strings.Replace(droidUser, `"claude-opus-4-7"`, `"`+droidID+`deepseek/pro"`, 1)
	if err := os.WriteFile(path, []byte(f), 0o644); err != nil {
		t.Fatal(err)
	}
	if d := a.Drift(); d == nil || d.Kind != "unwired" {
		t.Fatalf("drift with no entry: %+v", d)
	}
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	droidDefaultHasEntry(t, a, path, "deepseek/pro")
	if ms, order, _ := droidFile(t, path); ms[droidID+"deepseek/flash"] == nil {
		t.Errorf("the rest of the list: %v", order)
	}
}

// The whole round heals it too, as magpie runs it at start-up.
func TestDroidRoundPutsBackEveryEntry(t *testing.T) {
	a, path := droidOn(t)
	f := strings.Replace(droidUser, `"claude-opus-4-7"`, `"`+droidID+`deepseek/pro"`, 1)
	if err := os.WriteFile(path, []byte(f), 0o644); err != nil {
		t.Fatal(err)
	}
	SyncCatalog()
	droidDefaultHasEntry(t, a, path, "deepseek/pro")
}

// Once nothing serves the default (its provider off or removed, the model
// unticked there or turned off in Settings), "Apply again" wrote magpie's own spelling
// of it as Droid's model, took every entry of magpie's out and used up the
// model Droid was on before magpie. It says so instead, and changes
// nothing; disconnecting still puts the user's own model back.
func TestDroidDefaultNothingServes(t *testing.T) {
	for name, stop := range map[string]func(t *testing.T){
		"provider removed": func(t *testing.T) {
			if err := provider.Delete("deepseek"); err != nil {
				t.Fatal(err)
			}
		},
		"provider off": func(t *testing.T) {
			if err := provider.SetOff("deepseek", true); err != nil {
				t.Fatal(err)
			}
		},
		"model unticked": func(t *testing.T) {
			deepseekLists(t, "pro", "flash")
			deepseekServing(t, "flash")
		},
		"model off": func(t *testing.T) {
			if err := provider.DisableModels("deepseek/pro"); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			a, path := droidOn(t)
			stop(t)
			// as the sync leaves it: the catalog's own, without the default's
			if err := a.Sync(); err != nil {
				t.Fatal(err)
			}
			if ms, _, _ := droidFile(t, path); ms[droidID+"deepseek/pro"] != nil {
				droidDropEntry(t, path, droidID+"deepseek/pro")
			}
			before := readFile(path)
			d := a.Drift()
			if want := "magpie can't serve deepseek/pro any more. Pick another model for Droid."; d == nil || d.Kind != "unwired" || !d.Unserved || d.Detail != want {
				t.Errorf("drift: %+v, want %q", d, want)
			}
			if err := a.Reapply(); err == nil || !strings.Contains(err.Error(), "deepseek/pro") {
				t.Errorf("reapply: %v", err)
			}
			if got := readFile(path); got != before {
				t.Errorf("reapply wrote:\n%s\nwas:\n%s", got, before)
			}
			// with its provider gone the switch is off: connecting picks a
			// model that is served
			if !a.Wired() {
				if _, err := a.ConnectHow(); err != nil {
					t.Fatal(err)
				}
				if d := a.Drift(); d != nil {
					t.Errorf("drift after connecting: %+v", *d)
				}
			}
			if err := a.Disconnect(); err != nil {
				t.Fatal(err)
			}
			if got := a.Values()["model"]; got != "claude-opus-4-7" {
				t.Errorf("disconnected, Droid starts on %q, was claude-opus-4-7 before magpie", got)
			}
			_, order, _ := droidFile(t, path)
			if !slices.Equal(order, []string{"custom:Kimi-K2-[Groq]-0"}) {
				t.Errorf("disconnected, custom models: %v", order)
			}
		})
	}
}

// A settings.json that can't be read just now (another program holds it,
// on Windows) is not one whose entries are gone, and nothing is written
// over it.
func TestDroidUnreadableIsNotGone(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("no unreadable file by mode here")
	}
	a, path := droidOn(t)
	// written a while ago: the default is answered from what was read of it
	past := time.Now().Add(-time.Hour)
	if err := os.Chtimes(path, past, past); err != nil {
		t.Fatal(err)
	}
	if got := a.Values()["model"]; got != "magpie/deepseek/pro" {
		t.Fatalf("model %q", got)
	}
	before := readFile(path)
	if err := os.Chmod(path, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(path, 0o644) })
	want := "magpie can't read Droid's settings.json: permission denied"
	if d := a.Drift(); d == nil || d.Kind != "unwired" || d.Detail != want {
		t.Errorf("drift: %+v, want %q", d, want)
	}
	if err := a.Sync(); err == nil || err.Error() != want {
		t.Errorf("sync: %v", err)
	}
	if err := a.Apply("model", "magpie/deepseek/flash"); err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("a model set: %v", err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	if got := readFile(path); got != before {
		t.Errorf("written:\n%s", got)
	}
}

// settings.json that isn't JSON says so, and where, and is left as it is.
func TestDroidBadJSONNamesTheLine(t *testing.T) {
	a, path := droidOn(t)
	bad := "{\n  \"theme\": \"dark\"\n  \"sessionDefaultSettings\": {\"model\": \"" + droidID + "deepseek/pro\"}\n}\n"
	if err := os.WriteFile(path, []byte(bad), 0o644); err != nil {
		t.Fatal(err)
	}
	want := "magpie can't read Droid's settings.json: line 3 isn't valid JSON."
	if d := a.Drift(); d == nil || d.Kind != "unwired" || d.Detail != want {
		t.Errorf("drift: %+v, want %q", d, want)
	}
	for name, err := range map[string]error{
		"a model set": a.Apply("model", "magpie/deepseek/flash"),
		"reapply":     a.Reapply(),
	} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if got := readFile(path); got != bad {
		t.Errorf("written over:\n%s", got)
	}
}

// droid 1.40.0 reads none of a settings.json with a comma after a list's
// last value, so none of magpie's models. magpie, which reads one, called
// that right. Now the row says so, and the next sync or pick takes it out.
func TestDroidCommaAfterTheLast(t *testing.T) {
	for name, mend := range map[string]func(a *Agent) error{
		"sync":        func(a *Agent) error { return a.Sync() },
		"apply again": func(a *Agent) error { return a.Reapply() },
		"a pick":      func(a *Agent) error { return a.Apply("model", "magpie/deepseek/pro") },
	} {
		t.Run(name, func(t *testing.T) {
			a, path := droidOn(t)
			whole := readFile(path)
			end := strings.LastIndex(whole, "}")
			at := len(strings.TrimRight(whole[:end], " \r\n"))
			commaed := whole[:at] + ", // mine\n" + whole[end:]
			if err := os.WriteFile(path, []byte(commaed), 0o644); err != nil {
				t.Fatal(err)
			}
			line := 1 + strings.Count(whole[:at], "\n")
			want := "Droid can't read settings.json: there is a comma too many on line " + strconv.Itoa(line) + "."
			if d := a.Drift(); d == nil || d.Kind != "unwired" || d.Detail != want {
				t.Fatalf("drift: %+v, want %q", d, want)
			}
			if err := mend(a); err != nil {
				t.Fatal(err)
			}
			if got, want := readFile(path), whole[:at]+" // mine\n"+whole[end:]; got != want {
				t.Errorf("mended:\n%s\nwant:\n%s", got, want)
			}
			if d := a.Drift(); d != nil {
				t.Errorf("drift: %+v", *d)
			}
		})
	}
}

// Droid's default and its entries go in one write. Droid saves the same
// file: in between two, its copy could keep the default and lose the
// entries.
func TestDroidIsWrittenOnce(t *testing.T) {
	_, path := droidHome(t)
	if err := os.WriteFile(path, []byte(droidUser), 0o644); err != nil {
		t.Fatal(err)
	}
	a := droid(os.Getenv("HOME"))
	once := func(name string, set func() error) {
		t.Helper()
		var wrote []string
		err := edit.Filtered(func(p string, data []byte) []byte {
			if filepath.Base(p) == filepath.Base(path) && filepath.Base(filepath.Dir(p)) == filepath.Base(filepath.Dir(path)) {
				wrote = append(wrote, string(data))
			}
			return data
		}, set)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(wrote) != 1 {
			t.Errorf("%s: %d writes", name, len(wrote))
		}
		for _, w := range wrote {
			var f struct {
				CustomModels           []struct{ ID string }
				SessionDefaultSettings struct{ Model string }
			}
			if err := json.Unmarshal([]byte(w), &f); err != nil {
				t.Fatalf("%s: %v in\n%s", name, err, w)
			}
			on := f.SessionDefaultSettings.Model
			if strings.HasPrefix(on, droidID) != slices.ContainsFunc(f.CustomModels, func(m struct{ ID string }) bool { return strings.HasPrefix(m.ID, droidID) }) {
				t.Errorf("%s: starts on %q, its entries %v", name, on, f.CustomModels)
			}
			if strings.HasPrefix(on, droidID) && !slices.Contains(f.CustomModels, struct{ ID string }{on}) {
				t.Errorf("%s: no entry for %q", name, on)
			}
		}
	}
	once("connected", func() error { return a.Apply("model", "magpie/deepseek/pro") })
	droidDefaultHasEntry(t, a, path, "deepseek/pro")
	once("another model", func() error { return a.Apply("model", "magpie/deepseek/flash") })
	droidDefaultHasEntry(t, a, path, "deepseek/flash")
	once("disconnected", a.Disconnect)
	if got := readFile(path); got != droidUser {
		t.Errorf("disconnected:\n%s\nwas:\n%s", got, droidUser)
	}
}

// The user's edits to the default's entry stay when it leaves the list.
func TestDroidDefaultOffTheListKeepsTheUsersEdits(t *testing.T) {
	a, path := droidOn(t)
	b := readFile(path)
	at := strings.Index(b, `"model":"deepseek/pro"`)
	if at < 0 {
		at = strings.Index(b, `"model": "deepseek/pro"`)
	}
	if at < 0 {
		t.Fatalf("no deepseek/pro in\n%s", b)
	}
	b = b[:at] + `"extraArgs": {"top_p": 0.5}, ` + b[at:]
	if err := os.WriteFile(path, []byte(b), 0o644); err != nil {
		t.Fatal(err)
	}
	deepseekServing(t, "flash")
	SyncCatalog()
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	droidDefaultHasEntry(t, a, path, "deepseek/pro")
	ms, _, _ := droidFile(t, path)
	if x, _ := ms[droidID+"deepseek/pro"]["extraArgs"].(map[string]any); x["top_p"] != 0.5 {
		t.Errorf("the user's extraArgs went: %v", ms[droidID+"deepseek/pro"])
	}
}

// The model Droid was on before a disconnect isn't served any more: it
// connects on one that is, as a first connect does.
func TestDroidConnectedAgainOnAModelNothingServes(t *testing.T) {
	a, path := droidOn(t)
	if err := a.Disconnect(); err != nil {
		t.Fatal(err)
	}
	deepseekLists(t, "pro", "flash")
	deepseekServing(t, "flash")
	SyncCatalog()
	if _, err := a.ConnectHow(); err != nil {
		t.Fatal(err)
	}
	ref, ok := strings.CutPrefix(a.Values()["model"], "magpie/")
	if !ok || ref == "deepseek/pro" {
		t.Fatalf("connected on %q", a.Values()["model"])
	}
	ms, order, _ := droidFile(t, path)
	if ms[droidID+ref] == nil {
		t.Errorf("no entry for %s: %v", ref, order)
	}
	if d := a.Drift(); d != nil {
		t.Errorf("drift: %+v", *d)
	}
}

// Ticked again, an unticked default has its entry back at the next sync.
func TestDroidDefaultTickedAgain(t *testing.T) {
	a, path := droidOn(t)
	deepseekLists(t, "pro", "flash")
	deepseekServing(t, "flash")
	SyncCatalog()
	if ms, order, _ := droidFile(t, path); ms[droidID+"deepseek/pro"] != nil {
		t.Fatalf("a model the gateway refuses is offered: %v", order)
	}
	deepseekServing(t, "pro", "flash")
	SyncCatalog()
	droidDefaultHasEntry(t, a, path, "deepseek/pro")
}

// A settings.json with customModels twice, by hand or by another tool:
// Droid goes by the last (1.40.0), and magpie went by the first, so what it
// put there was there for magpie and not for Droid. One list is left, with
// the user's own from both.
func TestDroidListsTwice(t *testing.T) {
	const twice = `{
  // the first
  "customModels": [
    {"model": "kimi-k2", "displayName": "Kimi K2", "id": "custom:kimi", "apiKey": "${OLD}"},
    {"model": "glm-5", "displayName": "GLM", "baseUrl": "https://glm.example/v1"}, // mine
    {"model": "deepseek/pro", "id": "custom:magpie/deepseek/pro", "baseUrl": "http://127.0.0.1:1/v1"}
  ],
  "sessionDefaultSettings": {"model": "claude-old", "autonomyMode": "low"},
  "theme": "dark",
  "customModels": [
    {"model": "qwen", "displayName": "Qwen"},
    {"model": "kimi-k2", "displayName": "Kimi K2", "id": "custom:kimi", "apiKey": "${GROQ_API_KEY}"}
  ],
  "sessionDefaultSettings": {"model": "claude-opus-4-8", "autonomyMode": "high"}
}
`
	start := func(t *testing.T) (*Agent, string) {
		_, path := droidHome(t)
		if err := os.WriteFile(path, []byte(twice), 0o644); err != nil {
			t.Fatal(err)
		}
		return droid(os.Getenv("HOME")), path
	}
	// once checks the file as Droid reads it, and that nothing is in it
	// twice
	once := func(t *testing.T, path, model string, magpies bool) {
		t.Helper()
		raw := readFile(path)
		for _, k := range []string{`"customModels"`, `"sessionDefaultSettings"`, `"theme": "dark"`, "// the first"} {
			if n := strings.Count(raw, k); n != 1 {
				t.Errorf("%s is there %d times:\n%s", k, n, raw)
			}
		}
		var f struct {
			CustomModels           []map[string]any
			SessionDefaultSettings map[string]any
		}
		if err := json.Unmarshal(jsonc.ToJSON([]byte(raw)), &f); err != nil {
			t.Fatal(err)
		}
		if s := f.SessionDefaultSettings; s["model"] != model || s["autonomyMode"] != "high" {
			t.Errorf("Droid starts on %v, want %s", s, model)
		}
		var own []string
		ours := false
		for _, m := range f.CustomModels {
			if id, _ := m["id"].(string); strings.HasPrefix(id, droidID) {
				ours = ours || id == droidID+"deepseek/pro" && m["baseUrl"] == gatewayV1()
				continue
			}
			key, _ := m["apiKey"].(string)
			own = append(own, m["model"].(string)+key)
		}
		if want := []string{"qwen", "kimi-k2${GROQ_API_KEY}", "glm-5"}; !slices.Equal(own, want) {
			t.Errorf("the user's own: %v, want %v", own, want)
		}
		if ours != magpies {
			t.Errorf("magpie's entry there: %v, want %v\n%s", ours, magpies, raw)
		}
	}
	t.Run("connected and off", func(t *testing.T) {
		a, path := start(t)
		if v := a.Fields[0].Get(); v != "claude-opus-4-8" {
			t.Errorf("starts on %q", v)
		}
		if err := a.Apply("model", "magpie/deepseek/pro"); err != nil {
			t.Fatal(err)
		}
		once(t, path, droidID+"deepseek/pro", true)
		if d := a.Drift(); d != nil {
			t.Errorf("drift: %+v", *d)
		}
		if err := a.Apply("model", ""); err != nil {
			t.Fatal(err)
		}
		once(t, path, "claude-opus-4-8", false)
	})
	t.Run("another of the user's", func(t *testing.T) {
		a, path := start(t)
		if err := a.Apply("model", "custom:kimi"); err != nil {
			t.Fatal(err)
		}
		once(t, path, "custom:kimi", false)
	})
	t.Run("a second list after connecting", func(t *testing.T) {
		a, path := droidOn(t)
		raw := readFile(path)
		end := strings.LastIndex(raw, "}")
		at := len(strings.TrimRight(raw[:end], " \r\n"))
		own := `{"model": "glm-5", "displayName": "GLM"}`
		if err := os.WriteFile(path, []byte(raw[:at]+",\n  \"customModels\": ["+own+"]\n}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		// Droid has none of magpie's now
		if d := a.Drift(); d == nil || d.Kind != "unwired" {
			t.Errorf("drift: %+v", d)
		}
		if err := a.Sync(); err != nil {
			t.Fatal(err)
		}
		if d := a.Drift(); d != nil {
			t.Errorf("drift: %+v", *d)
		}
		ms, order, _ := droidFile(t, path)
		if len(order) < 3 || order[0] != "" || ms[""]["model"] != "glm-5" || order[1] != "custom:Kimi-K2-[Groq]-0" {
			t.Errorf("the user's own: %v", order)
		}
	})
}
