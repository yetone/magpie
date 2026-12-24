package provider

import (
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// The window and the CLI say the same words of TeleAgent (TELEAGENT_RISK
// in riskmark.js, TeleAgentRisk) and know the same packages (PLUGIN_OF,
// riskyPackages), each of a subscription both have a note for.
func TestTeleAgentRiskSaidAlike(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "gui", "assets", "riskmark.js"))
	if err != nil {
		t.Fatal(err)
	}
	js := string(b)
	if want := "const TELEAGENT_RISK = " + strconv.Quote(TeleAgentRisk) + ";"; !strings.Contains(js, want) {
		t.Errorf("riskmark.js doesn't say %s", want)
	}
	for id := range pluginRisks {
		if !strings.Contains(js, "\n  "+id+": ") {
			t.Errorf("riskmark.js's NOTES has nothing for %s", id)
		}
	}
	block := regexp.MustCompile(`(?s)const PLUGIN_OF = \{(.*?)\};`).FindStringSubmatch(js)
	if block == nil {
		t.Fatal("riskmark.js has no PLUGIN_OF")
	}
	known := map[string]string{}
	for _, m := range regexp.MustCompile(`"([^"]+)": "([^"]+)"`).FindAllStringSubmatch(block[1], -1) {
		known[m[1]] = m[2]
	}
	if !maps.Equal(known, riskyPackages) {
		t.Errorf("riskmark.js knows %v, magpie %v", known, riskyPackages)
	}
	for pkg, id := range riskyPackages {
		if pluginRisks[id] == "" {
			t.Errorf("%s: no note for %s", pkg, id)
		}
	}
}
