package agent

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/gateway"
	"gopkg.in/yaml.v3"
)

// dshSettingsRoutes are the routes under llm-pi-ai in a dsh home's
// settings.yaml.
func dshSettingsRoutes(t *testing.T, dir string) map[string]dshPiRoute {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "settings.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var s struct {
		Pi struct {
			Providers map[string]dshPiRoute `yaml:"providers"`
		} `yaml:"llm-pi-ai"`
	}
	if err := yaml.Unmarshal(b, &s); err != nil {
		t.Fatalf("%v:\n%s", err, b)
	}
	return s.Pi.Providers
}

// L on Discord: Magpie在agent接入的地址能否加个选择协议，选择chat，responses
// 或者messages，DeepSeek harness等都是支持多协议的. dsh's row has a Protocol
// pick as OpenCode 2's: unpicked each model is on the route of the API its
// provider serves it on; picked, every model is on the route of that API,
// the start moved with its model, the routes left with none gone, in the
// profile and settings.yaml alike, and a sync and a round after leave it.
func TestDshProtocolPickPutsEveryModelOnItsRoute(t *testing.T) {
	home, dir, web := dshProtocolHome(t)
	dshKeyFixture(dir)
	os.WriteFile(web, []byte("# Your patch layer for this dsh profile.\n"+dshMineRow), 0o644)
	a := dsh(home)
	if err := a.Field("model").Set("magpie/resp/gpt-5.5"); err != nil {
		t.Fatal(err)
	}
	f := a.Field("protocol")
	if f == nil || f.Label != "protocol" || !f.Quiet {
		t.Fatalf("dsh has no protocol row: %+v", f)
	}
	var values []string
	for _, o := range f.Options(nil) {
		values = append(values, o.Value)
	}
	if !slices.Equal(values, []string{"", "openai-completions", "openai-responses", "anthropic-messages"}) {
		t.Fatalf("options %q", values)
	}
	if f.Get() != "" {
		t.Fatalf("unpicked reads %q", f.Get())
	}
	all := []string{"deepseek/pro", "deepseek/flash", "resp/gpt-5.5", "anth/claude-sonnet-5"}
	for _, c := range []struct{ pick, route, base string }{
		{"anthropic-messages", "magpie-anthropic", gateway.URL()},
		{"openai-responses", "magpie-responses", gatewayV1()},
		{"openai-completions", "magpie", gatewayV1()},
	} {
		if err := f.Set(c.pick); err != nil {
			t.Fatal(err)
		}
		if f.Get() != c.pick {
			t.Fatalf("%s: reads %q", c.pick, f.Get())
		}
		b, _ := os.ReadFile(web)
		s := string(b)
		for name, ps := range map[string]map[string]dshPiRoute{"profile": dshPiProviders(t, web), "settings.yaml": dshSettingsRoutes(t, dir)} {
			for k, r := range ps {
				if k == "mine" {
					continue
				}
				if k != c.route {
					t.Fatalf("%s: %s still has route %s:\n%s", c.pick, name, k, s)
				}
				if r.API != c.pick || r.BaseURL != c.base || !slices.Equal(dshRouteModelIDs(r), all) {
					t.Fatalf("%s: %s's %s: %+v", c.pick, name, k, r)
				}
			}
			if _, ok := ps[c.route]; !ok {
				t.Fatalf("%s: %s has no %s:\n%s", c.pick, name, c.route, s)
			}
			if _, ok := ps["mine"]; name == "profile" && !ok {
				t.Fatalf("%s: the user's own route went:\n%s", c.pick, s)
			}
		}
		if !strings.Contains(s, "    provider: "+c.route+"\n") || a.Field("model").Get() != "magpie/resp/gpt-5.5" || a.Check() != "" {
			t.Fatalf("%s: start get %q, check %q:\n%s", c.pick, a.Field("model").Get(), a.Check(), s)
		}
		// a level of the route it is on now is taken
		if err := a.Field("effort").Set("high"); err != nil || a.Field("effort").Get() != "high" || a.Check() != "" {
			t.Fatalf("%s: effort %v %q %q", c.pick, err, a.Field("effort").Get(), a.Check())
		}
		b, _ = os.ReadFile(web)
		s = string(b)
		// a sync and a round leave the pick as it is
		if err := a.Sync(); err != nil {
			t.Fatal(err)
		}
		dshWiredOnce()
		if again, _ := os.ReadFile(web); string(again) != s {
			t.Fatalf("%s: written again:\n%s\nwas:\n%s", c.pick, again, s)
		}
	}
	// each model's own again: back on the route of its own API
	if err := f.Set(""); err != nil {
		t.Fatal(err)
	}
	ps := dshPiProviders(t, web)
	for k, want := range map[string]string{"magpie": "deepseek/pro", "magpie-responses": "resp/gpt-5.5", "magpie-anthropic": "anth/claude-sonnet-5"} {
		if !slices.Contains(dshRouteModelIDs(ps[k]), want) || ps[k].API != dshKindOf(k).api {
			t.Fatalf("each model's own: %s %+v", k, ps[k])
		}
	}
	if b, _ := os.ReadFile(web); !strings.Contains(string(b), "    provider: magpie-responses\n") || a.Check() != "" {
		t.Fatalf("each model's own: start\n%s", b)
	}
	if err := f.Set("chat"); err == nil {
		t.Fatal("a protocol not offered was taken")
	}
}

// The pick is the newer word: an api set for one of magpie's routes in
// dsh's Models page before it gives way, and one set there after it stays
// (dshAPI, TestDshRouteKeepsTheAPIPickedInDsh). Another home's pick is its
// own.
func TestDshProtocolPickTakesOverAnAPISetInDsh(t *testing.T) {
	home, dir, web := dshProtocolHome(t)
	dshKeyFixture(dir)
	os.WriteFile(web, []byte("# Your patch layer for this dsh profile.\n"), 0o644)
	a := dsh(home)
	if err := a.Field("model").Set("magpie/anth/claude-sonnet-5"); err != nil {
		t.Fatal(err)
	}
	// the user sets magpie's Anthropic route to Responses in dsh, the
	// profile and settings.yaml alike
	setAPI := func(path, route, api string) {
		t.Helper()
		b, _ := os.ReadFile(path)
		s := string(b)
		i := strings.Index(s, "  "+route+":\n")
		if i < 0 {
			t.Fatalf("no %s in %s:\n%s", route, path, s)
		}
		j := strings.Index(s[i:], "api: ")
		end := strings.Index(s[i+j:], "\n")
		os.WriteFile(path, []byte(s[:i+j]+"api: "+api+s[i+j+end:]), 0o644)
	}
	settings := filepath.Join(dir, "settings.yaml")
	setAPI(web, "magpie-anthropic", "openai-responses")
	setAPI(settings, "magpie-anthropic", "openai-responses")
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if r := dshPiProviders(t, web)["magpie-anthropic"]; r.API != "openai-responses" {
		t.Fatalf("the api set in dsh went before a pick: %+v", r)
	}
	if err := a.Field("protocol").Set("anthropic-messages"); err != nil {
		t.Fatal(err)
	}
	for name, ps := range map[string]map[string]dshPiRoute{"profile": dshPiProviders(t, web), "settings.yaml": dshSettingsRoutes(t, dir)} {
		if r := ps["magpie-anthropic"]; r.API != "anthropic-messages" || r.BaseURL != gateway.URL() || len(r.Models) != 4 {
			t.Fatalf("%s: the pick didn't take over: %+v", name, r)
		}
	}
	if d := a.Check(); d != "" {
		t.Fatal(d)
	}
	// set in dsh after the pick: theirs, kept by the next sync
	setAPI(web, "magpie-anthropic", "openai-responses")
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if r := dshPiProviders(t, web)["magpie-anthropic"]; r.API != "openai-responses" || len(r.Models) != 4 {
		t.Fatalf("the api set in dsh after the pick went: %+v", r)
	}
	// another dsh home has a pick of its own
	if v := dshProtocolPick(filepath.Join(home, "other", ".dsh")); v != "" {
		t.Fatalf("another home reads %q", v)
	}
	for _, p := range []string{dir, web, settings, filepath.Join(dir, "cordis.patch.yml")} {
		if v := dshProtocolPick(p); v != "anthropic-messages" {
			t.Fatalf("%s reads %q", p, v)
		}
	}
}

// A Gemini served on Google's API is on dsh's Gemini route unpicked; a pick
// moves it onto the picked route, Gemini's route goes, and its levels are
// the picked route's, xhigh among them, where Google's adapter refuses it.
func TestDshProtocolPickMovesAGeminiOffGooglesRoute(t *testing.T) {
	home, _, web := dshGeminiHome(t, "0.2.2-rc.5", "")
	a := dsh(home)
	if err := a.Field("model").Set("magpie/gem/gemini-3-flash"); err != nil {
		t.Fatal(err)
	}
	if _, ok := dshPiProviders(t, web)["magpie-gemini"]; !ok {
		t.Fatal("fixture: no Gemini route")
	}
	offered := func() []string {
		var out []string
		for _, o := range a.Field("effort").Options(map[string]string{"model": "magpie/gem/gemini-3-flash"}) {
			out = append(out, o.Value)
		}
		return out
	}
	if contains(offered(), "xhigh") {
		t.Fatalf("fixture: xhigh offered on Google's route: %v", offered())
	}
	if err := a.Field("protocol").Set("openai-responses"); err != nil {
		t.Fatal(err)
	}
	ps := dshPiProviders(t, web)
	if _, ok := ps["magpie-gemini"]; ok || !contains(dshRouteModelIDs(ps["magpie-responses"]), "gem/gemini-3-flash") {
		t.Fatalf("routes after the pick: %v", ps)
	}
	if !contains(offered(), "xhigh") {
		t.Fatalf("levels not the picked route's: %v", offered())
	}
	if err := a.Field("effort").Set("xhigh"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(web); !strings.Contains(string(b), "    provider: magpie-responses\n") || a.Check() != "" {
		t.Fatalf("start: %q\n%s", a.Check(), b)
	}
}

// An API picked for magpie takes a route off the one set in dsh's Models
// page with its address in the same write: Messages asked at the address
// for Responses isn't answered.
func TestDshProtocolPickMovesTheAddressWithTheAPI(t *testing.T) {
	home, dir, web := dshProtocolHome(t)
	dshKeyFixture(dir)
	writeFile(t, web, "# Your patch layer for this dsh profile.\n")
	a := dsh(home)
	if err := a.Field("model").Set("magpie/anth/claude-sonnet-5"); err != nil {
		t.Fatal(err)
	}
	settings := filepath.Join(dir, "settings.yaml")
	for _, p := range []string{web, settings} {
		s := readFile(p)
		if !strings.Contains(s, "api: anthropic-messages") {
			t.Fatalf("%s has no Messages route:\n%s", p, s)
		}
		writeFile(t, p, strings.ReplaceAll(s, "api: anthropic-messages", "api: openai-responses"))
	}
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if r := dshPiProviders(t, web)["magpie-anthropic"]; r.API != "openai-responses" || r.BaseURL != gatewayV1() {
		t.Fatalf("the API set in dsh: %+v", r)
	}
	seen, at := 0, t.TempDir()
	if err := edit.Filtered(func(p string, data []byte) []byte {
		var r dshPiRoute
		switch filepath.Base(p) {
		case "cordis.patch.yml":
			writeFile(t, filepath.Join(at, "list.yml"), string(data))
			r = dshPiProviders(t, filepath.Join(at, "list.yml"))["magpie-anthropic"]
		case "settings.yaml":
			writeFile(t, filepath.Join(at, "settings.yaml"), string(data))
			r = dshSettingsRoutes(t, at)["magpie-anthropic"]
		default:
			return data
		}
		if r.API == "anthropic-messages" {
			seen++
			if r.BaseURL != gateway.URL() {
				t.Errorf("%s: Messages at %s", filepath.Base(p), r.BaseURL)
			}
		}
		return data
	}, func() error { return a.Field("protocol").Set("anthropic-messages") }); err != nil {
		t.Fatal(err)
	}
	if seen < 2 {
		t.Errorf("the pick took over in %d files, want the list and settings.yaml", seen)
	}
}
