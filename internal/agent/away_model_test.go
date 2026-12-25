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

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
)

// aways are the ways a provider goes away for the moment without the user
// taking it, or a model of it, out of magpie.
var aways = map[string]func(t *testing.T, id string){
	"off for an hour": func(t *testing.T, id string) {
		if err := provider.SetOffFor(id, time.Now().Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
	},
	"its key missing": func(t *testing.T, id string) {
		b, err := os.ReadFile(provider.Path())
		if err != nil {
			t.Fatal(err)
		}
		out := regexp.MustCompile(`"key": *"k-`+id+`"`).ReplaceAllString(string(b), `"key": ""`)
		if out == string(b) {
			t.Fatalf("no key of %s's in %s", id, b)
		}
		writeFile(t, provider.Path(), out)
	},
}

func awayProvider(t *testing.T, id string, models ...string) {
	t.Helper()
	if err := provider.Save(provider.Provider{ID: id, Name: id, Key: "k-" + id, Chat: "https://" + id + ".test/v1", Models: models}); err != nil {
		t.Fatal(err)
	}
}

// Hexguu on X: Open Code Review "often says it is disconnected". Its config
// was on magpie all along: the provider of the model it was on had gone
// away for a while (paused, signed out of), and magpie then read
// magpie/<model> as another vendor's. The agent showed as not connected,
// and one whose model was picked in the agent itself as "changed outside
// magpie", with a Reconnect that put it on another model. No agent is
// taken for disconnected by a provider that is away.
func TestAwayProviderKeepsEveryAgentConnected(t *testing.T) {
	for name, away := range aways {
		t.Run(name, func(t *testing.T) {
			home, _ := codexHome(t, "", "")
			managed := claudeManaged
			claudeManaged = func() string { return filepath.Join(home, "managed-settings.json") }
			t.Cleanup(func() { claudeManaged = managed })
			awayProvider(t, "gone", "only-here", "other-one")
			type on struct {
				a             *Agent
				key, val, was string
				drift         string
			}
			kind := func(a *Agent) string {
				if d := a.Drift(); d != nil {
					return d.Kind + ": " + d.Detail
				}
				return ""
			}
			var ons []on
			for _, a := range All() {
				if a.Launch != nil || a.Native != nil || a.WSL != "" || len(a.Fields) == 0 {
					continue
				}
				if err := a.Connect(); err != nil || !a.Wired() || !a.Detected() {
					continue
				}
				vals := a.Values()
				f, opts := a.pickField(vals, func(o Option) bool { return o.Ref != "" })
				if f == nil {
					continue
				}
				here := slices.IndexFunc(opts, func(o Option) bool { return o.Ref == "gone/only-here" })
				other := slices.IndexFunc(opts, func(o Option) bool { return o.Ref == "fake/m1" })
				if here < 0 || other < 0 {
					continue
				}
				if err := a.Apply(f.Key, opts[other].Value); err != nil {
					continue
				}
				was := a.Values()[f.Key]
				if err := a.Apply(f.Key, opts[here].Value); err != nil || !a.Wired() {
					continue
				}
				ons = append(ons, on{a, f.Key, a.Values()[f.Key], was, kind(a)})
			}
			if len(ons) < 40 {
				t.Fatalf("only %d agents on gone/only-here", len(ons))
			}
			away(t, "gone")
			unsureForget()
			if served("gone/only-here") {
				t.Fatal("gone/only-here is still served")
			}
			check := func(when string) {
				t.Helper()
				for _, o := range ons {
					if !o.a.Wired() {
						t.Errorf("%s, %s: not connected, %s %q", o.a.ID, when, o.key, o.a.Values()[o.key])
					}
					if d := kind(o.a); d != o.drift {
						t.Errorf("%s, %s: drift %q, was %q", o.a.ID, when, d, o.drift)
					}
				}
			}
			check("set in magpie")
			// picked in the agent: magpie's record still has the one before
			for _, o := range ons {
				record(o.a.ID, o.key, o.was)
			}
			check("picked in the agent")
			// what magpie writes by itself when its list changes
			for _, o := range ons {
				if o.a.Sync == nil {
					continue
				}
				if err := o.a.Sync(); err != nil {
					t.Errorf("%s: sync: %v", o.a.ID, err)
				}
			}
			unsureForget()
			// dsh's list is its routes, written of what is served alone:
			// its Check says a session there can't start on one that is
			// away, which is so, and its start stays
			ons = slices.DeleteFunc(ons, func(o on) bool {
				if !isDshList(o.a.ID) {
					return false
				}
				if v := o.a.Values()[o.key]; v != o.val {
					t.Errorf("%s, synced: on %q, was %q", o.a.ID, v, o.val)
				}
				return true
			})
			check("synced")

			// one the user removed is still said
			if err := provider.Delete("gone"); err != nil {
				t.Fatal(err)
			}
			unsureForget()
			a, err := Find(ocrID)
			if err != nil {
				t.Fatal(err)
			}
			if d := a.Drift(); d == nil || d.Kind != "replaced" {
				t.Errorf("its provider removed: drift %+v, want replaced", d)
			}
			t.Logf("%d agents", len(ons))
		})
	}
}

// ocrAway is Open Code Review, on its own provider before magpie, on
// magpie/gone/a, whose provider is then away.
func ocrAway(t *testing.T, away func(*testing.T, string), more ...string) *Agent {
	t.Helper()
	syncHome(t)
	for _, p := range provider.All() {
		if !slices.Contains(more, p.ID) {
			provider.Delete(p.ID)
		}
	}
	awayProvider(t, "gone", "a", "b")
	a, err := Find(ocrID)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, a.Path, ocrOwnConfig)
	if err := a.Connect(); err != nil {
		t.Fatal(err)
	}
	if err := a.Apply("model", "magpie/gone/a"); err != nil {
		t.Fatal(err)
	}
	away(t, "gone")
	unsureForget()
	if !a.Wired() || a.Drift() != nil {
		t.Fatalf("connected %v, drift %+v", a.Wired(), a.Drift())
	}
	return a
}

// Connected still, an agent whose provider is away is one of those magpie
// takes out of their configs at Disconnect and at quit, and connects again
// at the next start on the model it was on, though nothing answers yet.
func TestAwayProviderDisconnectAndQuit(t *testing.T) {
	for name, away := range aways {
		t.Run(name, func(t *testing.T) {
			a := ocrAway(t, away)
			if served("gone/a") {
				t.Fatal("gone/a is still served")
			}
			restored, err := RestoreOnQuit([]*Agent{a})
			if err != nil || !slices.Equal(restored, []string{ocrID}) {
				t.Fatalf("restored on quit %v, %v", restored, err)
			}
			if v := a.Values()["model"]; v != "anthropic/claude-sonnet-4-6" {
				t.Fatalf("after quit it is on %q, not its own", v)
			}
			if _, err := RewireOnStart([]*Agent{a}); err != nil {
				t.Fatal(err)
			}
			if v := a.Values()["model"]; v != "magpie/gone/a" || !a.Wired() || a.Drift() != nil {
				t.Fatalf("after start it is on %q, connected %v, drift %+v", v, a.Wired(), a.Drift())
			}
			if err := a.Disconnect(); err != nil {
				t.Fatal(err)
			}
			if v := a.Values()["model"]; v != "anthropic/claude-sonnet-4-6" || a.Wired() {
				t.Fatalf("disconnected, it is on %q, connected %v", v, a.Wired())
			}
		})
	}
}

// With another model to be had, connecting it again doesn't put it on one
// whose provider is away.
func TestAwayProviderConnectAgain(t *testing.T) {
	a := ocrAway(t, func(t *testing.T, _ string) {})
	if err := a.Disconnect(); err != nil {
		t.Fatal(err)
	}
	awayProvider(t, "here", "c")
	aways["off for an hour"](t, "gone")
	unsureForget()
	if err := a.Connect(); err != nil {
		t.Fatal(err)
	}
	if v := a.Values()["model"]; v != "magpie/here/c" {
		t.Fatalf("connected on %q, want the one there is", v)
	}
}

// The user's own provider, picked in ocr, is theirs whatever magpie's is
// doing: not connected, and said to be so, never taken back.
func TestAwayProviderOwnPickWins(t *testing.T) {
	a := ocrAway(t, aways["off for an hour"])
	var c map[string]any
	if err := json.Unmarshal([]byte(readFile(a.Path)), &c); err != nil {
		t.Fatal(err)
	}
	c["provider"], c["model"] = "anthropic", "claude-sonnet-4-6"
	b, _ := json.Marshal(c)
	writeFile(t, a.Path, string(b))
	if a.Wired() {
		t.Error("connected on its own provider")
	}
	if d := a.Drift(); d == nil || d.Kind != "replaced" {
		t.Errorf("drift %+v, want replaced", d)
	}
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if v := a.Values()["model"]; v != "anthropic/claude-sonnet-4-6" {
		t.Errorf("taken back to %q", v)
	}
}

// The port moved while the provider is away: the gateway's address in Open
// Code Review's config is the new one, its model the one it was on.
func TestAwayProviderPortMoves(t *testing.T) {
	t.Setenv("MAGPIE_ADDR", "")
	a := ocrAway(t, aways["off for an hour"])
	was := gateway.URL()
	if c := readFile(a.Path); !strings.Contains(c, was+"/") {
		t.Fatalf("not at %s:\n%s", was, c)
	}
	on := OnGateway()
	// in the test's own home, once it has one: before ocrAway it would be
	// the port of every test after this one
	setPort(t, 3592)
	if _, err := Rewire(on); err != nil {
		t.Fatal(err)
	}
	if c := readFile(a.Path); !strings.Contains(c, "127.0.0.1:3592/") || strings.Contains(c, was+"/") {
		t.Errorf("not moved:\n%s", c)
	}
	if v := a.Values()["model"]; v != "magpie/gone/a" || !a.Wired() || a.Drift() != nil {
		t.Errorf("on %q, connected %v, drift %+v", v, a.Wired(), a.Drift())
	}
}

// Qwen Code finds its model by the entry magpie writes for it: that of a
// model whose provider is away stays through magpie's rounds as the file
// has it, but for the gateway's address, in both of its shapes.
func TestAwayProviderQwenKeepsItsEntry(t *testing.T) {
	for _, version := range []string{"0.28.0", "1.0.0"} {
		t.Run(version, func(t *testing.T) {
			t.Setenv("MAGPIE_ADDR", "")
			a, path := qwenCapsHome(t, version, "gone", []catalog.Model{{ID: "a", Name: "A", Context: 200000, Images: true}})
			awayProvider(t, "here", "c")
			setPort(t, 3591)
			if err := a.Apply("model", "magpie/gone/a"); err != nil {
				t.Fatal(err)
			}
			entry := func(id string) string {
				t.Helper()
				all := gjson.Get(readFile(path), qwenModels).Array()
				if version == "1.0.0" {
					all = gjson.Get(readFile(path), qwenProviders+".magpie.models").Array()
				}
				for _, e := range all {
					if e.Get("id").String() == id || e.Get("model").String() == id {
						return qwenSame(e.Raw)
					}
				}
				return ""
			}
			mine := func(m map[string]any) { m["note"] = "mine" }
			if version == "1.0.0" {
				qwen1xEditModel(t, path, "gone/a", mine)
			} else {
				qwenEditEntry(t, path, "gone/a", mine)
			}
			was := entry("gone/a")
			if !strings.Contains(was, "200000") || !strings.Contains(was, "mine") || entry("here/c") == "" {
				t.Fatalf("entries: %s, %s", was, entry("here/c"))
			}
			check := func(when, want string) {
				t.Helper()
				if got := entry("gone/a"); got != want {
					t.Errorf("%s: its entry is\n%s\nwant\n%s", when, got, want)
				}
				if entry("here/c") == "" {
					t.Errorf("%s: the others' entries are gone", when)
				}
				if v := a.Values()["model"]; v != "magpie/gone/a" || !a.Wired() || a.Drift() != nil {
					t.Errorf("%s: on %q, connected %v, drift %+v", when, v, a.Wired(), a.Drift())
				}
			}
			aways["off for an hour"](t, "gone")
			unsureForget()
			for range 2 {
				if err := a.Sync(); err != nil {
					t.Fatal(err)
				}
			}
			check("away", was)
			on := OnGateway()
			setPort(t, 3592)
			if _, err := Rewire(on); err != nil {
				t.Fatal(err)
			}
			check("the port moved", strings.ReplaceAll(was, ":3591", ":3592"))
			if c := readFile(path); !strings.Contains(c, ":3592") || strings.Contains(c, ":3591") {
				t.Errorf("not moved:\n%s", c)
			}
			// one the user takes out goes from the list
			if err := provider.Delete("gone"); err != nil {
				t.Fatal(err)
			}
			unsureForget()
			if err := a.Sync(); err != nil {
				t.Fatal(err)
			}
			if e := entry("gone/a"); e != "" {
				t.Errorf("its provider removed: still listed as %s", e)
			}
		})
	}
}
