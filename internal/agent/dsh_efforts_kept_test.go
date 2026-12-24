package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/settings"
	"gopkg.in/yaml.v3"
)

func dshModelEffortsNode(t *testing.T, providers *yaml.Node, route, id string) *yaml.Node {
	t.Helper()
	m := dshFindModelNode(yamlKey(providers, route), id)
	if m == nil {
		t.Fatalf("model %s not found on route %s", id, route)
	}
	return yamlKey(m, "reasoningEfforts")
}

func dshSetModelEffortsYAML(t *testing.T, providers *yaml.Node, route, id, snippet string) {
	t.Helper()
	m := dshFindModelNode(yamlKey(providers, route), id)
	if m == nil {
		t.Fatalf("model %s not found on route %s", id, route)
	}
	if snippet == "" {
		yamlDelKey(m, "reasoningEfforts")
		return
	}
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(snippet), &doc); err != nil || len(doc.Content) == 0 {
		t.Fatalf("parse %q: %v", snippet, err)
	}
	yamlSetKey(m, "reasoningEfforts", doc.Content[0])
}

func TestDshEffortsCanon(t *testing.T) {
	parse := func(s string) (string, bool) {
		var doc yaml.Node
		if err := yaml.Unmarshal([]byte(s), &doc); err != nil || len(doc.Content) == 0 {
			return "", false
		}
		return dshEffortsCanon(doc.Content[0])
	}
	a, okA := parse("\"off\": null\nhigh: high\nlow: low\n")
	b, okB := parse("low: low\noff: ~\nhigh: \"high\"\n")
	if !okA || !okB || a != b || a != `{"high":"high","low":"low","off":null}` {
		t.Fatalf("canon mismatch: a=(%q,%v) b=(%q,%v)", a, okA, b, okB)
	}
	if f, ok := parse("false"); !ok || f != "false" {
		t.Fatalf("false = (%q,%v), want (\"false\",true)", f, ok)
	}
	for _, bad := range []string{"null", "true", "{}", "[]", "off: null", "off: none", "low: null\nhigh: high", "low: \"\""} {
		if got, ok := parse(bad); ok {
			t.Errorf("expected %q invalid, got %q", bad, got)
		}
	}
	if got, ok := dshEffortsCanon(nil); ok || got != "" {
		t.Errorf("nil = (%q,%v)", got, ok)
	}
}

// rgb_cn on X: toggling "推理等级" on in dsh's Models page on a custom model
// with no catalog efforts writes reasoningEfforts (with off: null), which the
// next 30s KeepDshWired round overwrote. It now stays, an explicit false stays,
// removing it on a model with no catalog efforts stays off, and a no-op sync
// does not write the stash.
func TestDshEffortsKeptToggleOnAndNoopStash(t *testing.T) {
	syncHome(t)
	gw := "http://127.0.0.1:1"
	models := []catalog.Model{
		{ID: "apigateway/ds", Name: "DS", Context: 1000000, Output: 128000},
		{ID: "relay/reason", Name: "Reason", Context: 200000, Output: 16384, Efforts: []string{"low", "medium", "high"}},
	}
	providers := &yaml.Node{Kind: yaml.MappingNode}
	put := func() {
		t.Helper()
		if err := dshPutProviders(providers, true, models, gw, dshNames{}); err != nil {
			t.Fatal(err)
		}
	}
	put()
	if got := dshModelEffortsNode(t, providers, dshRoute, "apigateway/ds"); got != nil {
		t.Fatalf("unexpected initial reasoningEfforts: %v", got)
	}

	gen := filememo.Gen()
	put()
	if filememo.Gen() != gen {
		t.Fatal("a no-op sync wrote the stash")
	}

	// dsh's Models UI writes off: null plus low/medium/high when toggled on.
	dshSetModelEffortsYAML(t, providers, dshRoute, "apigateway/ds", "off: null\nlow: low\nmedium: medium\nhigh: high\n")
	dshSetModelEffortsYAML(t, providers, dshRoute, "relay/reason", "low: low\nhigh: ultra\n")
	put()

	if got, ok := dshEffortsCanon(dshModelEffortsNode(t, providers, dshRoute, "apigateway/ds")); !ok || got != `{"high":"high","low":"low","medium":"medium","off":null}` {
		t.Fatalf("apigateway/ds reasoningEfforts lost: (%q,%v)", got, ok)
	}
	if got, ok := dshEffortsCanon(dshModelEffortsNode(t, providers, dshRoute, "relay/reason")); !ok || got != `{"high":"ultra","low":"low"}` {
		t.Fatalf("relay/reason reasoningEfforts lost: (%q,%v)", got, ok)
	}

	gen = filememo.Gen()
	put()
	if filememo.Gen() != gen {
		t.Fatal("keeping hand-edited reasoningEfforts wrote the stash")
	}

	// Turning the switch off in dsh removes the field; explicit false stays.
	dshSetModelEffortsYAML(t, providers, dshRoute, "apigateway/ds", "")
	dshSetModelEffortsYAML(t, providers, dshRoute, "relay/reason", "false")
	put()

	if got := dshModelEffortsNode(t, providers, dshRoute, "apigateway/ds"); got != nil {
		t.Fatalf("apigateway/ds should stay off after removal, got %v", got)
	}
	if got, ok := dshEffortsCanon(dshModelEffortsNode(t, providers, dshRoute, "relay/reason")); !ok || got != "false" {
		t.Fatalf("relay/reason explicit false lost: (%q,%v)", got, ok)
	}
}

func TestDshEffortsKeptUpdatesMagpiesOwnAndRespectsSettings(t *testing.T) {
	syncHome(t)
	gw := "http://127.0.0.1:1"
	providers := &yaml.Node{Kind: yaml.MappingNode}
	put := func(efforts []string) {
		t.Helper()
		models := []catalog.Model{{ID: "relay/m", Name: "M", Efforts: efforts}}
		if err := dshPutProviders(providers, true, models, gw, dshNames{}); err != nil {
			t.Fatal(err)
		}
	}

	put([]string{"low", "high"})
	// Catalog expands: magpie's own prior value is updated, not frozen.
	put([]string{"low", "medium", "high", "max"})
	if got, ok := dshEffortsCanon(dshModelEffortsNode(t, providers, dshRoute, "relay/m")); !ok || got != `{"high":"high","low":"low","max":"max","medium":"medium"}` {
		t.Fatalf("catalog update did not replace magpie's own efforts: (%q,%v)", got, ok)
	}

	// Hand edit survives a subsequent catalog change.
	dshSetModelEffortsYAML(t, providers, dshRoute, "relay/m", "low: low\nhigh: custom\n")
	put([]string{"low", "high"})
	if got, ok := dshEffortsCanon(dshModelEffortsNode(t, providers, dshRoute, "relay/m")); !ok || got != `{"high":"custom","low":"low"}` {
		t.Fatalf("hand edit did not survive catalog change: (%q,%v)", got, ok)
	}

	// Explicit ModelEfforts in magpie overrides the hand edit.
	s := settings.Load()
	s.ModelEfforts = map[string][]string{"relay/m": {"low", "high"}}
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	put([]string{"low", "high"})
	if got, ok := dshEffortsCanon(dshModelEffortsNode(t, providers, dshRoute, "relay/m")); !ok || got != `{"high":"high","low":"low"}` {
		t.Fatalf("ModelEfforts did not override hand edit: (%q,%v)", got, ok)
	}

	// Explicit ModelEffortOverrides overrides the hand edit.
	s = settings.Load()
	s.ModelEfforts = nil
	s.ModelEffortOverrides = map[string][]string{"relay/m": {"low", "max"}}
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	dshSetModelEffortsYAML(t, providers, dshRoute, "relay/m", "low: low\nhigh: custom\n")
	put([]string{"low", "max"})
	if got, ok := dshEffortsCanon(dshModelEffortsNode(t, providers, dshRoute, "relay/m")); !ok || got != `{"low":"low","max":"max"}` {
		t.Fatalf("ModelEffortOverrides did not override hand edit: (%q,%v)", got, ok)
	}

	// Explicit ModelReasonless overrides the hand edit and omits reasoningEfforts.
	s = settings.Load()
	s.ModelEffortOverrides = nil
	s.ModelReasonless = map[string]bool{"relay/m": true}
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	dshSetModelEffortsYAML(t, providers, dshRoute, "relay/m", "low: low\nhigh: custom\n")
	put(nil)
	if got := dshModelEffortsNode(t, providers, dshRoute, "relay/m"); got != nil {
		t.Fatalf("ModelReasonless did not clear hand edit: %v", got)
	}
}

func TestDshEffortsKeptCrossRouteProtocolAndInvalid(t *testing.T) {
	syncHome(t)
	gw := "http://127.0.0.1:1"
	plain := []catalog.Model{{ID: "apigateway/ds", Name: "DS"}}
	providers := &yaml.Node{Kind: yaml.MappingNode}
	if err := dshPutProviders(providers, true, plain, gw, dshNames{}); err != nil {
		t.Fatal(err)
	}
	dshSetModelEffortsYAML(t, providers, dshRoute, "apigateway/ds", "off: null\nlow: low\nxhigh: xhigh\n")

	// Move to a per-provider route on the same openai-completions protocol: kept.
	grouped := []catalog.Model{{ID: "apigateway/ds", Name: "DS", Heading: "ApiGateway", HeadingKey: "apigateway"}}
	if err := dshPutProviders(providers, true, grouped, gw, dshNames{}); err != nil {
		t.Fatal(err)
	}
	keys := dshRouteKeys(providers)
	if len(keys) != 1 || keys[0] == dshRoute {
		t.Fatalf("expected moved per-provider route, got %v", keys)
	}
	if got, ok := dshEffortsCanon(dshModelEffortsNode(t, providers, keys[0], "apigateway/ds")); !ok || got != `{"low":"low","off":null,"xhigh":"xhigh"}` {
		t.Fatalf("hand edit lost across same-API route move: (%q,%v)", got, ok)
	}

	// Move onto google-generative-ai: xhigh must not cross the protocol boundary.
	gemini := []catalog.Model{{ID: "apigateway/ds", Name: "DS", Efforts: []string{"low", "high"}, APIs: []string{"gemini"}}}
	if err := dshPutProviders(providers, true, gemini, gw, dshNames{}); err != nil {
		t.Fatal(err)
	}
	gkey := dshRoute + "-gemini"
	if got, ok := dshEffortsCanon(dshModelEffortsNode(t, providers, gkey, "apigateway/ds")); !ok || got != `{"high":"high","low":"low"}` {
		t.Fatalf("efforts crossed onto gemini route: (%q,%v)", got, ok)
	}

	// Invalid YAML value is dropped rather than written back to break dsh.
	dshSetModelEffortsYAML(t, providers, gkey, "apigateway/ds", "off: null\n")
	if err := dshPutProviders(providers, true, gemini, gw, dshNames{}); err != nil {
		t.Fatal(err)
	}
	if got, ok := dshEffortsCanon(dshModelEffortsNode(t, providers, gkey, "apigateway/ds")); !ok || got != `{"high":"high","low":"low"}` {
		t.Fatalf("invalid reasoningEfforts was not replaced: (%q,%v)", got, ok)
	}

	// Generate gateway key isolates its stash entry from the host's record.
	before := stashShared()[dshEffortsWantedKey(gw)]
	genGW := "http://magpie-gen-test.invalid"
	genProviders := &yaml.Node{Kind: yaml.MappingNode}
	if err := dshPutProviders(genProviders, true, []catalog.Model{{ID: "gen/only", Name: "Gen"}}, genGW, dshNames{}); err != nil {
		t.Fatal(err)
	}
	if after := stashShared()[dshEffortsWantedKey(gw)]; after != before {
		t.Fatalf("Generate polluted host stash: before=%s after=%s", before, after)
	}
}

func TestDshProfilesEffortsCarriedIntoSettingsYAML(t *testing.T) {
	syncHome(t)
	gw := "http://127.0.0.1:1"
	dir := t.TempDir()
	webDir := filepath.Join(dir, "profiles", "web")
	deskDir := filepath.Join(dir, "profiles", "desktop")
	if err := os.MkdirAll(webDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(deskDir, 0o755); err != nil {
		t.Fatal(err)
	}
	models := []catalog.Model{
		{ID: "apigateway/ds", Name: "DS"},
		{ID: "relay/desk", Name: "Desk", Efforts: []string{"low", "high"}},
	}

	writeProfile := func(path string, edit func(providers *yaml.Node)) {
		t.Helper()
		items, err := dshPutRoute(nil, true, models, gw, dshNames{})
		if err != nil {
			t.Fatal(err)
		}
		if edit != nil {
			n, err := dshNode(items[0])
			if err != nil {
				t.Fatal(err)
			}
			edit(yamlMapping(yamlMapping(n, "config"), "providers"))
			items[0].lines, err = dshNodeLines(n)
			if err != nil {
				t.Fatal(err)
			}
		}
		if err := dshWrite(path, nil, items); err != nil {
			t.Fatal(err)
		}
	}

	// Seed wanted record first, then save hand edits (web edits ds, desktop edits desk).
	writeProfile(filepath.Join(webDir, "cordis.patch.yml"), nil)
	writeProfile(filepath.Join(webDir, "cordis.patch.yml"), func(p *yaml.Node) {
		dshSetModelEffortsYAML(t, p, dshRoute, "apigateway/ds", "off: null\nlow: low\nmedium: medium\nhigh: high\n")
	})
	writeProfile(filepath.Join(deskDir, "cordis.patch.yml"), func(p *yaml.Node) {
		dshSetModelEffortsYAML(t, p, dshRoute, "relay/desk", "low: low\nhigh: custom\n")
	})

	if err := dshSettingsRoute(dshSettings(dir), dir, true, models, gw); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(dshSettings(dir))
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	if !strings.Contains(text, "medium: medium") || !strings.Contains(text, "high: custom") {
		t.Fatalf("settings.yaml missed profile hand-edited reasoningEfforts:\n%s", text)
	}

	// Setting ModelReasonless in magpie clears the carried edit in settings.yaml too.
	s := settings.Load()
	s.ModelReasonless = map[string]bool{"apigateway/ds": true}
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	if err := dshSettingsRoute(dshSettings(dir), dir, true, models, gw); err != nil {
		t.Fatal(err)
	}
	raw, err = os.ReadFile(dshSettings(dir))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "medium: medium") {
		t.Fatalf("settings.yaml kept reasoningEfforts after ModelReasonless:\n%s", raw)
	}
}
