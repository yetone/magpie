package gui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
)

// The Add sheet's list of a plugin's providers (/api/providers' plugins)
// carries the risk its package.json declares (magpie.providers.<id>.risk,
// #9171), which riskmark.js marks and says before the first sign-in: the
// plugin's note as it wrote it, or none for magpie's own words. A provider
// it declares nothing for carries neither field.
func TestPluginSubsCarryDeclaredRisk(t *testing.T) {
	home := t.TempDir()
	testenv.SetHome(t, home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("MAGPIE_BUN", "")
	spec := filepath.Join(home, "risk-plugin")
	for path, body := range map[string]string{
		filepath.Join(spec, "package.json"): `{"name":"risk-plugin","version":"1.0.0","magpie":{"providers":{` +
			`"fb":{"risk":"Floatboat bans accounts it sees used outside its desktop app."},"seatly":{"risk":true}}}}`,
		filepath.Join(filepath.Dir(plugin.AuthPath()), "plugins.json"): `{"plugins":[{"spec":` + strconv.Quote(spec) + `}]}`,
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	plugin.UseCached([]plugin.Provider{{ID: "fb", Name: "Floatboat", Spec: spec}, {ID: "seatly", Name: "Seatly", Spec: spec}, {ID: "teleagent", Name: "TeleAgent", Spec: spec}, {ID: "xingchiapi", Name: "Xingchi", Spec: spec}, {ID: "plain", Name: "Plain", Spec: spec}})
	t.Cleanup(func() { plugin.UseCached(nil) })

	b, err := json.Marshal(pluginSubs())
	if err != nil {
		t.Fatal(err)
	}
	var subs []map[string]any
	if err := json.Unmarshal(b, &subs); err != nil {
		t.Fatal(err)
	}
	want := map[string][2]any{
		"fb":     {true, "Floatboat bans accounts it sees used outside its desktop app."},
		"seatly": {true, nil},
		// nothing declared: magpie knows it itself, in its own words
		// (TELEAGENT_RISK and XINGCHI_RISK in riskmark.js)
		"teleagent":  {true, nil},
		"xingchiapi": {true, nil},
		"plain":      {nil, nil},
	}
	if len(subs) != len(want) {
		t.Fatalf("listed %s", b)
	}
	for _, s := range subs {
		w, ok := want[s["id"].(string)]
		if !ok || s["risk"] != w[0] || s["riskNote"] != w[1] {
			t.Errorf("%v: risk %v, riskNote %v; want %v, %v", s["id"], s["risk"], s["riskNote"], w[0], w[1])
		}
	}
}

// The window and the CLI say the same words for a plugin's plain risk:
// true (PLUGIN_RISK in riskmark.js, provider.PluginRiskNote).
func TestPluginRiskNoteSaidAlike(t *testing.T) {
	js, err := os.ReadFile(filepath.Join("assets", "riskmark.js"))
	if err != nil {
		t.Fatal(err)
	}
	if want := "const PLUGIN_RISK = " + strconv.Quote(provider.PluginRiskNote) + ";"; !strings.Contains(string(js), want) {
		t.Fatalf("riskmark.js doesn't say %s", want)
	}
}
