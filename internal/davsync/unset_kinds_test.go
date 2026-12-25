package davsync

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/backup"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/profile"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// emptyLibrary is a library as library.Collect makes it with nothing in
// it: every list set, none holding anything, the default set of
// instructions.
func emptyLibrary() *library.Bundle {
	return &library.Bundle{
		Instructions: library.Instructions{Agents: []string{}, Sets: []library.InstrSet{{ID: "default", On: true}}, Each: true},
		MCP:          []*library.Server{}, Skills: []*library.CarriedSkill{},
		Subagents: &[]*library.Subagent{}, Commands: &[]*library.Command{}, Rules: &[]*library.Rule{},
		Hooks: &[]*library.Hook{}, Env: &[]*library.EnvVar{}, Plugins: &[]*library.CarriedPlugin{},
		SkillGroups: &[]library.SkillGroup{},
	}
}

// Every kind of thing the user can put in the library makes it set, or a
// computer with only that kind loses it to an empty computer that wrote
// the sync folder first (#8931: environment variables; skill groups and
// the instructions' sets and memory switch were left out the same way).
// A field added to library.Bundle fails here until it is counted in
// libraryUnset or said to hold nothing of its own.
func TestLibraryUnsetCountsEveryField(t *testing.T) {
	counted := map[string]func(*library.Bundle){
		"Instructions": func(l *library.Bundle) { l.Instructions.NoMemory = true },
		"Texts":        func(l *library.Bundle) { l.Texts = map[string]string{"default": "Be brief."} },
		"Extra":        func(l *library.Bundle) { l.Extra = map[string]string{"claude": "Use bun."} },
		"Subs": func(l *library.Bundle) {
			l.Subs = map[string]map[string]string{"default": {"testing.md": "Run go test."}}
		},
		"MCP":       func(l *library.Bundle) { l.MCP = []*library.Server{{Name: "github"}} },
		"Skills":    func(l *library.Bundle) { l.Skills = []*library.CarriedSkill{{Name: "pdf"}} },
		"Subagents": func(l *library.Bundle) { l.Subagents = &[]*library.Subagent{{Name: "reviewer"}} },
		"Commands":  func(l *library.Bundle) { l.Commands = &[]*library.Command{{Name: "ship"}} },
		"Rules":     func(l *library.Bundle) { l.Rules = &[]*library.Rule{{Name: "go"}} },
		"Hooks":     func(l *library.Bundle) { l.Hooks = &[]*library.Hook{{Name: "fmt"}} },
		"Env":       func(l *library.Bundle) { l.Env = &[]*library.EnvVar{{Name: "MY_CUSTOM_TOKEN", Value: "keep-me-123"}} },
		"Bili":      func(l *library.Bundle) { b := `{"recipes":[]}`; l.Bili = &b },
		"ClaudePlugins": func(l *library.Bundle) {
			l.ClaudePlugins = &library.ClaudePlugins{Marketplaces: map[string]json.RawMessage{"m": json.RawMessage(`{}`)}}
		},
		"Plugins": func(l *library.Bundle) { l.Plugins = &[]*library.CarriedPlugin{{Name: "review-kit"}} },
		"SkillGroups": func(l *library.Bundle) {
			l.SkillGroups = &[]library.SkillGroup{{Name: "docs", Skills: []string{"pdf"}}}
		},
	}
	// what holds nothing of the user's without the fields above
	exempt := map[string]string{
		"Icons":    "the servers' icons, nothing without a server",
		"NoAgents": "how the bundle was made: a magpie that shows no agent",
		"Without":  "how the bundle was made: the parts it leaves out",
	}
	if !libraryUnset(emptyLibrary()) {
		t.Fatal("a library with nothing in it is not unset")
	}
	typ := reflect.TypeOf(library.Bundle{})
	for i := range typ.NumField() {
		name := typ.Field(i).Name
		set, ok := counted[name]
		if !ok {
			if _, ok := exempt[name]; !ok {
				t.Errorf("library.Bundle.%s is neither counted by libraryUnset nor exempt", name)
			}
			continue
		}
		l := emptyLibrary()
		set(l)
		if libraryUnset(l) {
			t.Errorf("a library with only %s is unset", name)
		}
	}
	// the instructions' other kinds of thing the user made
	for name, set := range map[string]func(*library.Instructions){
		"a set of its own": func(in *library.Instructions) {
			in.Sets = append(in.Sets, library.InstrSet{ID: "work", Name: "Work"})
		},
		"the default set renamed":         func(in *library.Instructions) { in.Sets[0].Name = "Mine" },
		"a sub-rule of the default set's": func(in *library.Instructions) { in.Sets[0].Subs = []string{"testing.md"} },
	} {
		l := emptyLibrary()
		set(&l.Instructions)
		if libraryUnset(l) {
			t.Errorf("a library with %s is unset", name)
		}
	}
	// where the text goes and which set is on are nothing without a text
	l := emptyLibrary()
	l.Instructions.Agents, l.Instructions.Active = []string{"claude", "codex"}, "default"
	if !libraryUnset(l) {
		t.Error("the agents the empty text goes to made the library set")
	}
}

// Every kind of thing a part carries counts the same way: the providers'
// search APIs and plugins, the gateway keys and account groups beside
// the settings. A field added to backup.Bundle fails here until it is
// counted by unset, or said to hold nothing of its own.
func TestPartsUnsetCountEveryField(t *testing.T) {
	type sample struct {
		part string
		set  func(*backup.Bundle)
	}
	changed := settings.Defaults()
	changed.Theme = "dark"
	counted := map[string]sample{
		"Providers":     {"providers", func(b *backup.Bundle) { b.Providers = []provider.Provider{{ID: "relay", Name: "Relay"}} }},
		"Groups":        {"providers", func(b *backup.Bundle) { b.Groups = []provider.Group{{ID: "fast", Name: "Fast"}} }},
		"Searches":      {"providers", func(b *backup.Bundle) { b.Searches = &[]provider.SearchAPI{{Vendor: "tavily", Key: "tvly-1"}} }},
		"Plugins":       {"providers", func(b *backup.Bundle) { b.Plugins = &[]plugin.Entry{{Spec: "opencode-x-auth"}} }},
		"Proxies":       {"providers", func(b *backup.Bundle) { b.Proxies = &[]settings.NamedProxy{{ID: "home", Name: "Home"}} }},
		"Settings":      {"settings", func(b *backup.Bundle) { b.Settings = &changed }},
		"GatewayKeys":   {"settings", func(b *backup.Bundle) { b.GatewayKeys = &[]access.Key{{ID: "k1", Name: "CI", Secret: "sk-1"}} }},
		"AccountGroups": {"settings", func(b *backup.Bundle) { b.AccountGroups = &[]access.AccountGroup{{ID: "g1", Name: "Team"}} }},
		"Profiles":      {"profiles", func(b *backup.Bundle) { b.Profiles = map[string]profile.Profile{"work": {}} }},
		"Library": {"library", func(b *backup.Bundle) {
			b.Library = emptyLibrary()
			b.Library.Env = &[]*library.EnvVar{{Name: "A", Value: "1"}}
		}},
		"AgentFiles": {agentFilesPart, func(b *backup.Bundle) {
			b.AgentFiles = &[]library.AgentFile{{Agent: "claude", Keys: []library.AgentKey{{}}}}
		}},
	}
	exempt := map[string]string{
		"Version": "how the file was made", "Created": "how the file was made", "App": "how the file was made",
		"Keys": "how the file was made", "ProvidersKeys": "how the file was made",
		"SettingsKeys": "how the file was made", "LibraryKeys": "how the file was made",
		"Icons":       "the providers' pictures: nothing without a provider",
		"Order":       "the providers' order: nothing without a provider",
		"GroupOrder":  "the routing groups' order: nothing without a group",
		"AutoGroups":  "the choices about found groups: nothing without a provider",
		"Agents":      "its part is never unset",
		"SignIns":     "its part is never unset",
		"Memory":      "its part is never unset",
		"Usage":       "a backup's, not synced",
		"PluginsLeft": "a backup file's: the names of what it leaves out, none in a sync's",
	}
	empty := func() backup.Bundle {
		d := settings.Defaults()
		return backup.Bundle{Settings: &d, GatewayKeys: &[]access.Key{}, AccountGroups: &[]access.AccountGroup{},
			Searches: &[]provider.SearchAPI{}, Plugins: &[]plugin.Entry{}, Library: emptyLibrary(), AgentFiles: &[]library.AgentFile{}}
	}
	for _, p := range []string{"providers", "settings", "profiles", "library", agentFilesPart} {
		if !unset(empty(), p) {
			t.Fatalf("an empty bundle's %s is not unset", p)
		}
	}
	typ := reflect.TypeOf(backup.Bundle{})
	for i := range typ.NumField() {
		name := typ.Field(i).Name
		s, ok := counted[name]
		if !ok {
			if _, ok := exempt[name]; !ok {
				t.Errorf("backup.Bundle.%s is neither counted by unset nor exempt", name)
			}
			continue
		}
		b := empty()
		s.set(&b)
		if unset(b, s.part) {
			t.Errorf("a bundle with only %s has its %s part unset", name, s.part)
		}
	}
	// the LAN key is each computer's own default one: nothing of the user's
	b := empty()
	b.GatewayKeys = &[]access.Key{{ID: "lan", Name: "LAN", Secret: "sk-lan", LAN: true}}
	if !unset(b, "settings") {
		t.Error("the LAN key alone made the settings set")
	}
}

// A computer with only a web search API's key joining a folder an empty
// computer wrote first keeps it and sends it up: the providers part
// brought down mirrors the search APIs, and an empty list took the key
// away (the class of #8931 in the providers part).
func TestSyncEmptyFirstKeepsSearchAPIs(t *testing.T) {
	fake := &fakeDAV{files: map[string][]byte{}, etags: map[string]string{}, dirs: map[string]bool{"/dav": true}}
	srv := httptest.NewServer(fake)
	defer srv.Close()
	ctx := context.Background()
	cfg := Config{URL: srv.URL + "/dav/", User: "me", Password: "pw", Passphrase: "correct horse", Keys: true}
	searches := func(t *testing.T) []string {
		t.Helper()
		var out []string
		for _, a := range provider.StoredSearchAPIs() {
			out = append(out, a.Vendor+"="+a.Key)
		}
		return out
	}

	a := newComputer(t)
	a.use(t)
	Configure(cfg)
	if err := Now(ctx); err != nil {
		t.Fatal(err)
	}

	b := newComputer(t)
	b.use(t)
	if err := provider.SetSearchAPI(provider.SearchAPI{Vendor: "tavily", Key: "tvly-keep-me"}); err != nil {
		t.Fatal(err)
	}
	Configure(cfg)
	if err := Now(ctx); err != nil {
		t.Fatal(err)
	}
	if got := searches(t); len(got) != 1 || got[0] != "tavily=tvly-keep-me" {
		t.Fatalf("the joining computer's search APIs = %v, want [tavily=tvly-keep-me]", got)
	}

	a.use(t)
	if err := Now(ctx); err != nil {
		t.Fatal(err)
	}
	if got := searches(t); len(got) != 1 || got[0] != "tavily=tvly-keep-me" {
		t.Fatalf("the first computer's search APIs after syncing = %v, want [tavily=tvly-keep-me]", got)
	}
}
