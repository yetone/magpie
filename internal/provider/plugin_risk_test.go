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

// The window and the CLI say the same words of TeleAgent (TELEAGENT_RISK
// in riskmark.js, TeleAgentRisk) and know the same packages (PLUGIN_OF,
// riskyPackages), each of a subscription both have a note for.
func TestTeleAgentRiskSaidAlike(t *testing.T) {
	js := riskmark(t)
	if want := "const TELEAGENT_RISK = " + strconv.Quote(TeleAgentRisk) + ";"; !strings.Contains(js, want) {
		t.Errorf("riskmark.js doesn't say %s", want)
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
