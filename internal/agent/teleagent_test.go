package agent

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/gateway"
)

func teleAgentForTest(t *testing.T, home, uid string) *Agent {
	t.Helper()
	id := teleAgentID + "#" + uid
	for _, a := range teleAgentAgents(home) {
		if a.ID == id {
			return a
		}
	}
	t.Fatalf("%s wasn't discovered", id)
	return nil
}

func teleAgentEnabledForTest(t *testing.T, path string) ([]string, bool) {
	t.Helper()
	items, present, err := teleAgentEnabled(path)
	if err != nil {
		t.Fatal(err)
	}
	return items, present
}

func TestTeleAgentDiscoversAccountsAndFindsTheirIDs(t *testing.T) {
	home := syncHome(t)
	writeFile(t, teleAgentConfigPath(home, "uid-b"), `{}`)
	writeFile(t, teleAgentConfigPath(home, "uid-a"), `{}`)
	all := teleAgentAgents(home)
	if len(all) != 2 || all[0].ID != "teleagent#uid-a" || all[1].ID != "teleagent#uid-b" {
		t.Fatalf("accounts: %+v", all)
	}
	for _, a := range all {
		if a.ListsFor() != teleAgentID || a.Icon != "teleagent-color" || len(a.UA) != 0 || !a.Detected() || a.About().Description == "" {
			t.Errorf("%s: catalog %q icon %q UA %v detected %v about %+v", a.ID, a.ListsFor(), a.Icon, a.UA, a.Detected(), a.About())
		}
	}
	if a, err := FindIn(all[:1], "teleagent"); err != nil || a.ID != "teleagent#uid-a" {
		t.Fatalf("one account's unique prefix: %v %v", a, err)
	}
	if _, err := FindIn(all, "teleagent"); err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Fatalf("two accounts took the bare prefix: %v", err)
	}
	if a, err := FindIn(all, "teleagent#uid-b"); err != nil || a.ID != "teleagent#uid-b" {
		t.Fatalf("full id: %v %v", a, err)
	}
}

func TestTeleAgentAccountsKeepIndependentState(t *testing.T) {
	home := syncHome(t)
	pathA := teleAgentConfigPath(home, "a")
	pathB := teleAgentConfigPath(home, "b")
	writeFile(t, pathA, `{}`)
	writeFile(t, pathB, `{"enabled_providers":["mine"]}`)
	a, b := teleAgentForTest(t, home, "a"), teleAgentForTest(t, home, "b")
	if err := a.Apply("model", "magpie/relay/glm-4.6"); err != nil {
		t.Fatal(err)
	}
	if got, _ := edit.GetJSON(pathA, "provider.magpie.options.apiKey"); got != agentKeyAt(teleAgentID, gateway.URL()) {
		t.Fatalf("the shared teleagent key wasn't written: %q", got)
	}
	if items, present := teleAgentEnabledForTest(t, pathA); present || len(items) != 0 {
		t.Fatalf("a without an allow-list was restricted on connect: %v %v", items, present)
	}
	if items, _ := teleAgentEnabledForTest(t, pathB); !slices.Equal(items, []string{"mine"}) {
		t.Fatalf("b changed with a: %v", items)
	}
	if err := b.Apply("model", "magpie/relay/glm-4.6"); err != nil {
		t.Fatal(err)
	}
	if stashShared()[teleAgentKey(a)] == "" || stashShared()[teleAgentKey(b)] == "" {
		t.Fatal("each account didn't get its own takeover state")
	}
	if err := a.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if items, present := teleAgentEnabledForTest(t, pathA); present || len(items) != 0 {
		t.Fatalf("a after disconnect: %v %v", items, present)
	}
	if edit.HasJSON(pathA, openCodeV1Key) {
		t.Fatal("a's provider, absent before its takeover, wasn't removed")
	}
	if items, _ := teleAgentEnabledForTest(t, pathB); !slices.Equal(items, []string{"mine", "magpie"}) {
		t.Fatalf("b changed when a disconnected: %v", items)
	}
	if err := b.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if items, present := teleAgentEnabledForTest(t, pathB); !present || !slices.Equal(items, []string{"mine"}) {
		t.Fatalf("b after disconnect: %v %v", items, present)
	}
}

func TestTeleAgentEnabledProvidersRestore(t *testing.T) {
	for _, tc := range []struct {
		name, enabled string
		later         bool
		want          []string
		wantPresent   bool
	}{
		{name: "absent", enabled: "", wantPresent: false},
		{name: "empty", enabled: `"enabled_providers":[],`, want: []string{}, wantPresent: true},
		{name: "original members and a later one", enabled: `"enabled_providers":["mine"],`, later: true, want: []string{"mine", "later"}, wantPresent: true},
		{name: "magpie already present", enabled: `"enabled_providers":["magpie"],`, want: []string{"magpie"}, wantPresent: true},
		{name: "magpie and a later member", enabled: `"enabled_providers":["magpie"],`, later: true, want: []string{"magpie", "later"}, wantPresent: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := syncHome(t)
			path := teleAgentConfigPath(home, "uid")
			writeFile(t, path, "// keep this comment\n{"+tc.enabled+`"model":"mine/model",}`+"\n")
			a := teleAgentForTest(t, home, "uid")
			if err := a.Apply("model", "magpie/relay/glm-4.6"); err != nil {
				t.Fatal(err)
			}
			items, present := teleAgentEnabledForTest(t, path)
			magpies := 0
			for _, item := range items {
				if item == magpieID {
					magpies++
				}
			}
			if tc.name == "absent" {
				if present {
					t.Fatalf("an absent allow-list was created on connect: %v", items)
				}
			} else if tc.name == "absent" {
				if present {
					t.Fatalf("an absent allow-list was created on connect: %v", items)
				}
			} else if !present || magpies != 1 {
				t.Fatalf("after connect: %v %v", items, present)
			}
			if tc.later {
				items = append(items, "later")
				if err := edit.SetJSON(path, edit.KV{Path: "enabled_providers", Value: items}); err != nil {
					t.Fatal(err)
				}
			}
			if err := a.Disconnect(); err != nil {
				t.Fatal(err)
			}
			items, present = teleAgentEnabledForTest(t, path)
			if present != tc.wantPresent || !slices.Equal(items, tc.want) {
				t.Fatalf("after disconnect: %v %v, want %v %v\n%s", items, present, tc.want, tc.wantPresent, readFile(path))
			}
			if !strings.Contains(readFile(path), "// keep this comment") {
				t.Fatalf("JSONC comment lost:\n%s", readFile(path))
			}
		})
	}
}

func TestTeleAgentRestoresProviderRawAndSyncDoesNotRewrite(t *testing.T) {
	home := syncHome(t)
	path := teleAgentConfigPath(home, "uid")
	writeFile(t, path, `// before
{
  // enabled comment
  "enabled_providers": ["mine"],
  // provider comment
  "provider": {"magpie":{"name":"mine","options":{"baseURL":"https://mine.test"},"models":{"mine/model":{"name":"Mine"}}}},
  "model": "mine/model",
  "theme": "dark",
}
`)
	f := pluggedFile{path, "json"}
	original, ok := f.raw(openCodeV1Key)
	if !ok {
		t.Fatal("the fixture has no original provider")
	}
	a := teleAgentForTest(t, home, "uid")
	if err := a.Apply("model", "magpie/relay/glm-4.6"); err != nil {
		t.Fatal(err)
	}
	first := []byte(readFile(path))
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if second := []byte(readFile(path)); !bytes.Equal(first, second) {
		t.Fatalf("the second sync wrote an unchanged config:\n%s\n%s", first, second)
	}
	if err := a.Apply("model", "mine/model"); err != nil {
		t.Fatal(err)
	}
	restored, ok := f.raw(openCodeV1Key)
	if !ok || !sameJSON(restored, json.RawMessage(original)) {
		t.Fatalf("provider raw wasn't restored:\n%s\nwant:\n%s", restored, original)
	}
	if items, _ := teleAgentEnabledForTest(t, path); !slices.Equal(items, []string{"mine"}) {
		t.Fatalf("enabled after returning to the user's model: %v", items)
	}
	for _, comment := range []string{"// before", "// enabled comment", "// provider comment"} {
		if !strings.Contains(readFile(path), comment) {
			t.Errorf("%q lost:\n%s", comment, readFile(path))
		}
	}
	// Take the same handwritten provider over once more, then leave from
	// the connected state: Disconnect itself restores that raw value too.
	if err := a.Apply("model", "magpie/relay/glm-4.6"); err != nil {
		t.Fatal(err)
	}
	if err := a.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if after, _ := f.raw(openCodeV1Key); !sameJSON(after, json.RawMessage(original)) {
		t.Fatal("Disconnect overwrote the user's provider after it was restored")
	}
}

func TestTeleAgentRefusesUnknownEnabledProviders(t *testing.T) {
	for _, body := range []string{
		`{"enabled_providers": [`,
		`{"enabled_providers": "mine"}`,
		`{"enabled_providers": null}`,
	} {
		home := syncHome(t)
		path := teleAgentConfigPath(home, "uid")
		writeFile(t, path, body)
		a := teleAgentForTest(t, home, "uid")
		if err := a.Apply("model", "magpie/relay/glm-4.6"); err == nil {
			t.Fatalf("%s: connected with enabled_providers unknown", body)
		}
		if got := readFile(path); got != body {
			t.Fatalf("an unreadable config was written over:\n%s", got)
		}
		if stashShared()[teleAgentKey(a)] != "" {
			t.Fatalf("%s: a failed read was stashed as a takeover", body)
		}
	}
}

func TestTeleAgentLeavesAProviderItNeverTookOver(t *testing.T) {
	home := syncHome(t)
	path := teleAgentConfigPath(home, "uid")
	writeFile(t, path, `{"enabled_providers":["magpie"],"model":"magpie/relay/glm-4.6","provider":{"magpie":{"name":"handwritten"}}}`)
	f := pluggedFile{path, "json"}
	original, _ := f.raw(openCodeV1Key)
	a := teleAgentForTest(t, home, "uid")
	if err := a.Field("model").Set(""); err != nil {
		t.Fatal(err)
	}
	if got, _ := f.raw(openCodeV1Key); !sameJSON(got, json.RawMessage(original)) {
		t.Fatalf("a handwritten provider magpie never took over changed: %s, want %s", got, original)
	}
	if items, _ := teleAgentEnabledForTest(t, path); !slices.Equal(items, []string{"magpie"}) {
		t.Fatalf("a handwritten enabled list changed: %v", items)
	}
}

func TestTeleAgentSyncLeavesAnUnconnectedAccount(t *testing.T) {
	home := syncHome(t)
	path := teleAgentConfigPath(home, "uid")
	writeFile(t, path, "// unchanged\n{\"enabled_providers\":[\"mine\"],\"model\":\"mine/model\"}\n")
	before := readFile(path)
	a := teleAgentForTest(t, home, "uid")
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if after := readFile(path); after != before {
		t.Fatalf("an unconnected account was taken over by Sync:\n%s\nwant:\n%s", after, before)
	}
	if stashShared()[teleAgentKey(a)] != "" {
		t.Fatal("an unconnected Sync created takeover state")
	}
}

func TestTeleAgentDiscoversTheConfigHome(t *testing.T) {
	home := syncHome(t)
	cfg := filepath.Join(home, "xdg-config")
	path := filepath.Join(cfg, "TeleAgent", "users", "uid", "TeleAgent.jsonc")
	writeFile(t, path, `{}`)
	for _, a := range onMachineAll(home, cfg) {
		if a.ID == "teleagent#uid" {
			if a.Path != path {
				t.Fatalf("config home path = %q, want %q", a.Path, path)
			}
			return
		}
	}
	t.Fatal("TeleAgent account under XDG_CONFIG_HOME wasn't discovered")
}

func TestTeleAgentDisconnectKeepsOriginallyEnabledMagpieAfterRepair(t *testing.T) {
	home := syncHome(t)
	path := teleAgentConfigPath(home, "uid")
	writeFile(t, path, `{"enabled_providers":["magpie"],"model":"mine/model"}`)
	a := teleAgentForTest(t, home, "uid")
	if err := a.Apply("model", "magpie/relay/glm-4.6"); err != nil {
		t.Fatal(err)
	}
	if err := edit.SetJSON(path, edit.KV{Path: "enabled_providers", Value: []string{}}); err != nil {
		t.Fatal(err)
	}
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if items, _ := teleAgentEnabledForTest(t, path); !slices.Equal(items, []string{"magpie"}) {
		t.Fatalf("Sync did not repair enabled_providers: %v", items)
	}
	if err := a.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if items, present := teleAgentEnabledForTest(t, path); !present || !slices.Equal(items, []string{"magpie"}) {
		t.Fatalf("Disconnect removed the originally enabled magpie: %v %v", items, present)
	}
}

func TestTeleAgentAllowListCreatedDuringConnection(t *testing.T) {
	home := syncHome(t)
	path := teleAgentConfigPath(home, "uid")
	writeFile(t, path, `{"model":"mine/model"}`)
	a := teleAgentForTest(t, home, "uid")
	if err := a.Apply("model", "magpie/relay/glm-4.6"); err != nil {
		t.Fatal(err)
	}
	if items, present := teleAgentEnabledForTest(t, path); present || len(items) != 0 {
		t.Fatalf("connect created an allow-list: %v %v", items, present)
	}
	// A restrictive list created by the user during the connection needs magpie
	// added for this connection, and Disconnect takes only that addition away.
	if err := edit.SetJSON(path, edit.KV{Path: "enabled_providers", Value: []string{"later"}}); err != nil {
		t.Fatal(err)
	}
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if items, _ := teleAgentEnabledForTest(t, path); !slices.Equal(items, []string{"later", "magpie"}) {
		t.Fatalf("Sync did not extend the new allow-list: %v", items)
	}
	if err := a.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if items, present := teleAgentEnabledForTest(t, path); !present || !slices.Equal(items, []string{"later"}) {
		t.Fatalf("Disconnect did not preserve the user's new list: %v %v", items, present)
	}
}
