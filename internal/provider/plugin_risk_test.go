package provider

import (
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// The window and the CLI say the same words of TeleAgent and Xingchi
// (TELEAGENT_RISK and XINGCHI_RISK in riskmark.js, TeleAgentRisk,
// XingchiRisk) and know the same packages (PLUGIN_OF, riskyPackages), each
// of a subscription both have a note for.
func TestPluginRisksSaidAlike(t *testing.T) {
	js := riskmark(t)
	for name, note := range map[string]string{"TELEAGENT_RISK": TeleAgentRisk, "XINGCHI_RISK": XingchiRisk} {
		if want := "const " + name + " = " + strconv.Quote(note) + ";"; !strings.Contains(js, want) {
			t.Errorf("riskmark.js doesn't say %s", want)
		}
	}
	for id := range pluginRisks {
		if !noted(js, id) {
			t.Errorf("riskmark.js's NOTES has nothing for %s", id)
		}
	}
	known := pluginOf(t, js)
	maps.DeleteFunc(known, func(pkg, _ string) bool { return strings.HasPrefix(pkg, "@magpie-community/") })
	if !maps.Equal(known, riskyPackages) {
		t.Errorf("riskmark.js knows %v, magpie %v", known, riskyPackages)
	}
	for pkg, id := range riskyPackages {
		if pluginRisks[id] == "" {
			t.Errorf("%s: no note for %s", pkg, id)
		}
	}
}

// Xingchi's note is on every plugin for it, whatever it calls its provider
// (the ids and names here are the ones published by 12-27), and on nothing
// of another site's.
func TestEveryXingchiPluginWarns(t *testing.T) {
	for id, want := range map[string]string{
		"xingchi": XingchiRisk, "xingchiapi": XingchiRisk, "xingchi-pro": XingchiRisk,
		"teleagent": TeleAgentRisk, "omniai": "", "my-xingchi": "", "": "",
	} {
		if got := pluginRiskOf(id); got != want {
			t.Errorf("provider %q: %q, want %q", id, got, want)
		}
	}
	for spec, want := range map[string]string{
		"magpie-plugin-xingchi":                        XingchiRisk,
		"magpie-plugin-xingchi@0.12.15":                XingchiRisk,
		"magpie-xingchiapi":                            XingchiRisk,
		"github:orionnnnnnn/magpie-plugin-xingchi-pro": XingchiRisk,
		"github:someone/Magpie-XingChi":                XingchiRisk,
		"magpie-plugin-gateways":                       XingchiRisk,
		"magpie-plugin-juhe":                           XingchiRisk,
		"magpie-plugin-freemodel@0.15.14":              XingchiRisk,
		"magpie-plugin-xin-om":                         XingchiRisk,
		"opencode-teleagent-auth":                      TeleAgentRisk,
		"magpie-checkin-auto":                          "",
		"@magpie-community/opencode-gemini-web-auth":   "",
	} {
		if _, got := PluginAddRisk(spec); got != want {
			t.Errorf("plugin %s: %q, want %q", spec, got, want)
		}
	}
}

// Each plugin of magpie's own that signs in to a subscription riskmark.js
// has a note for is marked on Discover before it is installed, as its
// sign-in says it after that: every built-in's that moved onto one, and
// Antigravity's two.
func TestOwnPluginsMarkedBeforeInstall(t *testing.T) {
	js := riskmark(t)
	want := map[string][]string{agyCLIPackage: {"agy-cli"}, AgyTUIPackage: {"agy-tui"}}
	for id, m := range movers {
		if noted(js, id) {
			want[m.pkg] = append(want[m.pkg], id)
		}
	}
	known := pluginOf(t, js)
	for pkg, ids := range want {
		if !slices.Contains(ids, known[pkg]) {
			t.Errorf("PLUGIN_OF has %q for %s, want one of %q", known[pkg], pkg, ids)
		}
	}
	for pkg := range known {
		if strings.HasPrefix(pkg, "@magpie-community/") && want[pkg] == nil {
			t.Errorf("PLUGIN_OF has %s, of no subscription with a note", pkg)
		}
	}
}

// riskmark is riskmark.js as it is.
func riskmark(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "gui", "assets", "riskmark.js"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// noted is whether js's NOTES says something of the subscription id.
func noted(js, id string) bool {
	return strings.Contains(js, "\n  "+id+": ") || strings.Contains(js, "\n  "+strconv.Quote(id)+": ")
}

// pluginOf is js's PLUGIN_OF: a subscription by the package signing in to it.
func pluginOf(t *testing.T, js string) map[string]string {
	t.Helper()
	block := regexp.MustCompile(`(?s)const PLUGIN_OF = \{(.*?)\};`).FindStringSubmatch(js)
	if block == nil {
		t.Fatal("riskmark.js has no PLUGIN_OF")
	}
	known := map[string]string{}
	for _, m := range regexp.MustCompile(`"([^"]+)": "([^"]+)"`).FindAllStringSubmatch(block[1], -1) {
		known[m[1]] = m[2]
	}
	return known
}
