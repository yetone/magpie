package agent

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
)

// OpenChamber runs its own OpenCode on OpenCode's config, and lists the
// models picked for it on its page, not OpenCode's (mlf6669,
// plugins#2239): through the gateway, its plugin's fallback and, with
// OpenCode on magpie too, only in OpenChamber's OpenCode.
func TestOpenChamberListsItsOwnModels(t *testing.T) {
	home, _ := codexHome(t, "", "")
	reasonCatalog(t)
	openCodeAt(t, "2.3.2")
	cfg := filepath.Join(home, ".config")
	if err := provider.SetHiddenModels("openchamber", []string{"rsn/plan"}); err != nil {
		t.Fatal(err)
	}
	ch, oc := openChamber(home, cfg), opencode(home, cfg)
	if err := ch.Apply("model", "magpie/think/deep"); err != nil {
		t.Fatal(err)
	}
	served := func(client string) []string {
		t.Helper()
		agent, l := gateway.OpenCodeModels(client, true, "")
		var ids []string
		for _, m := range l {
			ids = append(ids, m.ID)
		}
		if want := openCodeListOf(client); client != "" && agent != want {
			t.Fatalf("%q: agent %s, want %s", client, agent, want)
		}
		return ids
	}
	hidden := func(ids []string) bool {
		return !slices.Contains(ids, "rsn/plan") && slices.Contains(ids, "think/deep")
	}

	// OpenChamber alone: the provider is there for it, so the plugin's
	// list is its own whichever app says it started OpenCode
	for _, c := range []string{"openchamber", "opencode", "cli"} {
		if ids := served(c); !hidden(ids) {
			t.Fatalf("OpenChamber alone, %q is listed %v", c, ids)
		}
	}
	// one that doesn't say is a WSL distro's, on a config of its own
	all := len(served(""))
	if ids := served(""); hidden(ids) {
		t.Fatalf("a plugin that doesn't say is listed %v", ids)
	}
	pluginOff := pluginOf(oc.Path)
	var data struct {
		Shared  bool           `json:"shared"`
		V2      []any          `json:"v2"`
		Chamber map[string]any `json:"chamber"`
	}
	json.Unmarshal([]byte(pluginJSON(t, pluginOff)), &data)
	if !data.Shared || data.Chamber != nil || len(data.V2) != all-1 {
		t.Fatalf("OpenChamber alone, the plugin has %s", pluginJSON(t, pluginOff))
	}

	// OpenCode on magpie too: each its own
	if err := oc.Apply("model", "magpie/think/deep"); err != nil {
		t.Fatal(err)
	}
	if ids := served("openchamber"); !hidden(ids) {
		t.Fatalf("OpenChamber's OpenCode is listed %v", ids)
	}
	for _, c := range []string{"opencode", ""} {
		if ids := served(c); hidden(ids) || len(ids) != all {
			t.Fatalf("OpenCode (%q) is listed %v", c, ids)
		}
	}
	if err := ch.Sync(); err != nil {
		t.Fatal(err)
	}
	plugin := pluginOf(oc.Path)
	data.Chamber = nil
	json.Unmarshal([]byte(pluginJSON(t, plugin)), &data)
	if !data.Shared || data.Chamber == nil || len(data.V2) != all {
		t.Fatalf("both on magpie, the plugin has %s", pluginJSON(t, plugin))
	}

	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no node to run the plugin")
	}
	file := filepath.Join(home, "magpie-models.mjs")
	if err := os.WriteFile(file, []byte(plugin), 0o644); err != nil {
		t.Fatal(err)
	}
	live, _ := json.Marshal(map[string]any{
		"opencode2":             map[string]any{"models": []any{map[string]any{"id": "live/everyone", "entry": map[string]any{"name": "E"}}}},
		"opencode2#openchamber": map[string]any{"models": []any{map[string]any{"id": "live/chamber", "entry": map[string]any{"name": "C"}}}},
		"opencode2#opencode":    map[string]any{"models": []any{map[string]any{"id": "live/opencode", "entry": map[string]any{"name": "O"}}}},
	})
	run := func(mode, client string) []string {
		t.Helper()
		abs, _ := filepath.Abs(filepath.Join("testdata", "opencode", "drive-plugin.mjs"))
		cmd := exec.Command(node, abs, file, mode)
		cmd.Env = append(os.Environ(), "MAGPIE_SERVED="+string(live), "OPENCODE_CLIENT="+client)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s %q: %v\n%s", mode, client, err, out)
		}
		var r map[string]any
		if err := json.Unmarshal(out, &r); err != nil {
			t.Fatalf("%s %q: %v\n%s", mode, client, err, out)
		}
		var ids []string
		for id := range r {
			ids = append(ids, id)
		}
		slices.Sort(ids)
		return ids
	}
	// the plugin says which app started its OpenCode, OpenCode's own
	// when OPENCODE_CLIENT isn't set
	if ids := run("v2-up", "openchamber"); !slices.Equal(ids, []string{"live/chamber"}) {
		t.Fatalf("OpenChamber's OpenCode, magpie up: %v", ids)
	}
	if ids := run("v2-up", ""); !slices.Equal(ids, []string{"live/opencode"}) {
		t.Fatalf("OpenCode, magpie up: %v", ids)
	}
	// magpie down: the list magpie had for each
	if ids := run("v2-down", "openchamber"); !hidden(ids) {
		t.Fatalf("OpenChamber's OpenCode, magpie down: %v", ids)
	}
	if ids := run("v2-down", ""); hidden(ids) || len(ids) != all {
		t.Fatalf("OpenCode, magpie down: %v", ids)
	}
}

// pluginJSON is the data magpie wrote into its plugin's source.
func pluginJSON(t *testing.T, src string) string {
	t.Helper()
	_, rest, ok := strings.Cut(src, "\nconst M = ")
	if !ok {
		t.Fatalf("no data in the plugin: %s", src)
	}
	data, _, _ := strings.Cut(rest, "\n")
	if !json.Valid([]byte(data)) {
		t.Fatalf("the plugin's data isn't JSON: %s", data)
	}
	return data
}
