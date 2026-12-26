package agent

import (
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

func poolOf(t *testing.T) {
	t.Helper()
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Key: "k", Responses: "http://127.0.0.1:1/v1", Chat: "http://127.0.0.1:1/v1", Models: []string{"m1", "m2", "m3"}}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{ID: "pool", Name: "Pool", Members: []string{"relay/m1", "relay/m2"}}); err != nil {
		t.Fatal(err)
	}
}

// One group removed left the agents on it on a group that was gone, while
// several removed at once moved them (QingLong-C, #11568).
func TestDeleteGroupMovesTheAgentsOnIt(t *testing.T) {
	for what, del := range map[string]func() ([]Move, error){
		"one":     func() ([]Move, error) { return DeleteGroup("pool") },
		"several": func() ([]Move, error) { return DeleteGroups([]string{"pool"}) },
	} {
		t.Run(what, func(t *testing.T) {
			home, read := codexHome(t, `{"tokens":{"access_token":"x","id_token":"x.e30.x"}}`, "model = \"gpt-5.5\"\n")
			poolOf(t)
			if err := codex(home).Field("model").Set("group/pool"); err != nil {
				t.Fatal(err)
			}
			moved, err := del()
			if err != nil {
				t.Fatal(err)
			}
			if len(moved) != 1 || moved[0].Agent != "Codex" || moved[0].Field != "model" || moved[0].From != "group/pool" || moved[0].Error != "" {
				t.Errorf("moved: %+v", moved)
			}
			if cfg := read(); strings.Contains(cfg, "group/pool") {
				t.Errorf("still on it:\n%s", cfg)
			}
		})
	}
}

// #8913 (X-SCI-TECH): one group removed by its own delete stayed as
// magpie/group/<id> in the agents' own settings, and in magpie's record of
// what it set on them (applied.json), with the gateway serving it no more.
func TestDeleteGroupIsTakenOffTheRecord(t *testing.T) {
	reseatHome(t)
	if err := provider.SaveGroup(provider.Group{ID: "mine", Name: "Mine", Members: []string{"cop/gpt-5", "ds/gpt-5"}}); err != nil {
		t.Fatal(err)
	}
	h, c := mustFind(t, "hermes"), mustFind(t, "claude")
	mustApplyAs(t, h, "model", "magpie/group/mine", "magpie/group/mine")
	mustApplyAs(t, c, "model", "group/mine", "group/mine")
	record := func() string {
		b, err := os.ReadFile(appliedPath())
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if n := strings.Count(record(), "group/mine"); n != 2 {
		t.Fatalf("the record names the group %d times before:\n%s", n, record())
	}
	moved, err := DeleteGroup("mine")
	if err != nil || len(moved) != 2 {
		t.Fatalf("moved %+v, %v", moved, err)
	}
	for _, a := range []*Agent{h, c} {
		got := a.Field("model").Get()
		if _, _, ok := provider.Resolve(strings.TrimPrefix(got, "magpie/")); !ok || !a.Wired() {
			t.Errorf("%s is on %q (wired %v)", a.ID, got, a.Wired())
		}
		if b, err := os.ReadFile(a.Path); err != nil || strings.Contains(string(b), "group/mine") {
			t.Errorf("%s's own settings: %v\n%s", a.ID, err, b)
		}
		if d := appliedOf(a.ID).Fields["model"]; d != got {
			t.Errorf("%s: the record has %q, its settings %q", a.ID, d, got)
		}
	}
	if strings.Contains(record(), "group/mine") {
		t.Errorf("the record still names it:\n%s", record())
	}
}

// Codex's [memories] model is in Codex's own config, which no setting of
// magpie's names: it holds its group too, and nothing is moved when the
// removal is refused.
func TestDeleteGroupCodexMemoriesAreOn(t *testing.T) {
	home, read := codexHome(t, `{"tokens":{"access_token":"x","id_token":"x.e30.x"}}`, "model = \"gpt-5.5\"\n")
	poolOf(t)
	cx := codex(home)
	for _, key := range []string{"model", "memories"} {
		if err := cx.Field(key).Set("group/pool"); err != nil {
			t.Fatal(err)
		}
	}
	was := read()
	moved, err := DeleteGroup("pool")
	var used *provider.GroupInUse
	if !errors.As(err, &used) || err.Error() != "Pool is used by Codex memories model: pick another model there first" {
		t.Fatalf("removed under the memories: %v", err)
	}
	if len(moved) != 0 || read() != was {
		t.Errorf("refused, yet moved %+v:\n%s", moved, read())
	}
	// a config that can't be read may name it
	if err := os.WriteFile(cx.Path, []byte("model = \n[memories"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := DeleteGroup("pool"); err == nil || !strings.Contains(err.Error(), "Codex's config") {
		t.Errorf("unreadable config: %v", err)
	}
	if err := os.WriteFile(cx.Path, []byte(strings.ReplaceAll(was, `"group/pool"`, `"gpt-5.4"`)), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := DeleteGroup("pool"); err != nil {
		t.Errorf("no longer on it: %v", err)
	}
}

// What a refusal calls an agent's setting is what the agent's card does:
// its name, and the field's label, over the setting named.
func TestJobModelLabels(t *testing.T) {
	codexHome(t, `{}`, "model = \"gpt-5.5\"\n")
	poolOf(t)
	was := provider.AgentHere
	t.Cleanup(func() { provider.AgentHere = was })
	provider.AgentHere = func(id string) bool {
		if !slices.ContainsFunc(All(), func(a *Agent) bool { return a.ID == id }) {
			t.Errorf("no agent %q", id)
		}
		return true
	}
	s := settings.Load()
	s.CodexCompactModel, s.AgySubagentModel, s.DesktopSubagentModel, s.DshCompactModel = "group/pool", "group/pool", "group/pool", "group/pool"
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	var used *provider.GroupInUse
	if _, err := DeleteGroup("pool"); !errors.As(err, &used) {
		t.Fatal(err)
	}
	if len(used.Groups[0].Places) != 4 {
		t.Errorf("places: %v", used)
	}
	for _, p := range used.Groups[0].Places {
		i := slices.IndexFunc(All(), func(a *Agent) bool { return a.Name == p.Agent })
		if i < 0 {
			t.Errorf("%s: no agent of that name", p)
			continue
		}
		if !slices.ContainsFunc(All()[i].Fields, func(f Field) bool {
			return f.Label == p.Label && strings.TrimPrefix(f.Get(), "magpie/") == "group/pool"
		}) {
			t.Errorf("%s: no field of that label on the group", p)
		}
	}
}

// A model left out of Codex's list can do Codex's background work, its
// compaction and its memories, as it could already read its images and
// name its threads; one turned off for every agent can't (QingLong-C,
// #11568). What the session runs on still comes from the list.
func TestCodexBackgroundTakesAModelLeftOutOfItsList(t *testing.T) {
	home, read := codexHome(t, `{"tokens":{"access_token":"x","id_token":"x.e30.x"}}`, "model = \"gpt-5.5\"\n")
	poolOf(t)
	cx := codex(home)
	if err := cx.Field("model").Set("relay/m1"); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetHiddenModels("codex", []string{"relay/m2"}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetAgentsOff([]string{"relay/m3"}, true); err != nil {
		t.Fatal(err)
	}
	has := func(key, id string) bool {
		return slices.ContainsFunc(cx.Field(key).Options(cx.Values()), func(o Option) bool { return o.Ref == id })
	}
	for _, key := range []string{"compact_model", "memories"} {
		v, err := cx.Spell(key, "relay/m2")
		if err != nil || v != "relay/m2" || !has(key, "relay/m2") {
			t.Errorf("%s: %q %v, offered %v", key, v, err, has(key, "relay/m2"))
		}
		if err := cx.Field(key).Set(v); err != nil || cx.Field(key).Get() != "relay/m2" {
			t.Errorf("%s set: %v, reads %q", key, err, cx.Field(key).Get())
		}
		if _, err := cx.Spell(key, "relay/m3"); err == nil || !strings.Contains(err.Error(), "turned off for agents on magpie's Gateway page") || has(key, "relay/m3") {
			t.Errorf("%s took a model off for agents: %v, offered %v", key, err, has(key, "relay/m3"))
		}
	}
	if !strings.Contains(read(), `extract_model = "relay/m2"`) {
		t.Errorf("config:\n%s", read())
	}
	for _, key := range []string{"model", "subagent", "subagent_model"} {
		if _, err := cx.Spell(key, "relay/m2"); err == nil || !strings.Contains(err.Error(), "isn't shown it") || has(key, "relay/m2") {
			t.Errorf("%s: %v, offered %v", key, err, has(key, "relay/m2"))
		}
	}
	// the provider's models stay together, the one left out among them
	var at []string
	for _, o := range cx.Field("compact_model").Options(nil) {
		at = append(at, o.Ref)
	}
	if i, j := slices.Index(at, "relay/m1"), slices.Index(at, "relay/m2"); i < 0 || j < 0 || i-j != 1 && j-i != 1 {
		t.Errorf("offered: %v", at)
	}
}
