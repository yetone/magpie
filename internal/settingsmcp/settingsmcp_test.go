package settingsmcp

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/settingsapi"
	"github.com/yetone/magpie/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

// home gives the test a home of its own, with a Codex in it on model m2.
func home(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	testenv.SetHome(t, root)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(root, ".cache"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(root, ".local", "share"))
	t.Setenv("APPDATA", filepath.Join(root, "AppData", "Roaming"))
	t.Setenv("CODEX_HOME", filepath.Join(root, ".codex"))
	os.MkdirAll(filepath.Join(root, ".codex"), 0o755)
	os.WriteFile(filepath.Join(root, ".codex", "config.toml"), []byte("model = \"m2\"\n"), 0o600)
	return root
}

func call(t *testing.T, name, args string) (string, error) {
	t.Helper()
	return tools{}.Call(context.Background(), name, json.RawMessage(args))
}

func codex(t *testing.T) *agent.Agent {
	t.Helper()
	a, err := agent.Find("codex")
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// Nothing get_config or list_settings say carries a key, a token, a
// proxy's password, a base URL's user, OpenTelemetry's headers or the
// words the user masks, wherever magpie keeps them.
func TestNoSecretIsRead(t *testing.T) {
	home(t)
	const (
		key, key2, keyName = "sk-relay-0123456789", "sk-second-0123456789", "second@example.com"
		urlPass, proxyPass = "pw-in-url", "proxy-pass"
		pluginPass, update = "plugin-pass", "update-pass"
		syncPass           = "sync-pass"
		otelToken, word    = "otel-token", "masked-word"
	)
	secrets := []string{key, key2, keyName, urlPass, proxyPass, pluginPass, update, syncPass, otelToken, word}
	if err := provider.Save(provider.Provider{
		ID: "relay", Name: "Relay", Key: key, Keys: []provider.KeyAccount{{Name: keyName, Key: key2}},
		Chat: "https://someone:" + urlPass + "@relay.example/v1", Models: []string{"m1", "m2"},
		Headers: map[string]string{"X-Api-Key": key},
	}); err != nil {
		t.Fatal(err)
	}
	s := settings.Load()
	s.Proxy = "http://u:" + proxyPass + "@10.0.0.1:8080"
	s.PluginProxy = "http://u:" + pluginPass + "@10.0.0.1:8080"
	s.UpdateProxy = "http://u:" + update + "@10.0.0.1:8080"
	s.SyncProxy = "http://u:" + syncPass + "@10.0.0.1:8080"
	s.OTel = settings.OTel{Enabled: true, Endpoint: "https://otel.example", Headers: map[string]string{"Authorization": "Bearer " + otelToken}}
	s.RedactWords = []string{word}
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(settings.Path()); !strings.Contains(string(raw), proxyPass) || !strings.Contains(string(raw), word) {
		t.Fatalf("the fixture isn't saved: %s", raw)
	}
	var said []string
	for _, c := range [][2]string{{getConfigTool, `{}`}, {listSettingsTool, `{}`}, {listSettingsTool, `{"query":"proxy"}`}, {listModelsTool, `{}`}} {
		out, err := call(t, c[0], c[1])
		if err != nil {
			t.Fatalf("%s: %v", c[0], err)
		}
		said = append(said, out)
	}
	all := strings.Join(said, "\n")
	for _, s := range secrets {
		if strings.Contains(all, s) {
			t.Errorf("%q was read:\n%s", s, all)
		}
	}
	if !strings.Contains(said[0], `"host": "relay.example"`) || !strings.Contains(said[0], `"accounts": 2`) {
		t.Errorf("the provider isn't described:\n%s", said[0])
	}
	if !strings.Contains(said[2], hiddenValue) {
		t.Errorf("a proxy isn't said hidden:\n%s", said[2])
	}
}

// Every setting is read only, hidden or written here by a choice made in
// this file: a setting added to settingsapi.Keys is read only until it is
// put in Writable, and no hidden one is written.
func TestEverySettingIsClassified(t *testing.T) {
	for k := range Writable {
		if !settingsapi.Known(k) {
			t.Errorf("Writable names %q, which settingsapi doesn't know", k)
		}
		if slices.Contains(Hidden, k) {
			t.Errorf("%q is hidden and written", k)
		}
	}
	for _, k := range Hidden {
		if !settingsapi.Known(k) {
			t.Errorf("Hidden names %q, which settingsapi doesn't know", k)
		}
	}
	// a setting whose value can hold a secret is hidden
	for _, k := range settingsapi.Keys {
		f, _ := settingsapi.Field(k)
		lk := strings.ToLower(k)
		secretish := strings.Contains(lk, "proxy") || strings.Contains(lk, "otel") || strings.Contains(lk, "redactwords")
		if secretish && f.Type.Kind() != reflect.Bool && !slices.Contains(Hidden, k) {
			t.Errorf("%q can hold a secret and isn't hidden", k)
		}
	}
}

// set_setting saves a Settings › Models choice as `magpie settings set`
// does, and null puts it back to its default; every other setting stays.
func TestSetSettingRoundTrip(t *testing.T) {
	home(t)
	s := settings.Load()
	s.Theme = "dark"
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	out, err := call(t, setSettingTool, `{"key":"vision","value":"off"}`)
	if err != nil || settings.Load().Vision != "off" || !strings.Contains(out, `"now": "off"`) {
		t.Fatalf("%s %v, vision %q", out, err, settings.Load().Vision)
	}
	if _, err := call(t, setSettingTool, `{"key":"groupSink","value":"on"}`); err != nil || !settings.Load().GroupSink {
		t.Fatalf("groupSink: %v", err)
	}
	if _, err := call(t, setSettingTool, `{"key":"imageTimeout","value":"5"}`); err != nil || settings.Load().ImageTimeout != 5 {
		t.Fatalf("imageTimeout: %v %d", err, settings.Load().ImageTimeout)
	}
	// a list given as words between commas is the list; settings.Save
	// then checks each searcher, as it does for the window
	f, _ := settingsapi.Field("searcherThen")
	if got, err := typed("searcherThen", f.Type, json.RawMessage(`"a, b"`)); err != nil || string(got) != `["a","b"]` {
		t.Fatalf("searcherThen: %s %v", got, err)
	}
	if _, err := call(t, setSettingTool, `{"key":"searcherThen","value":"a, b"}`); err == nil || len(settings.Load().SearcherThen) != 0 {
		t.Fatalf("searchers no provider has were saved: %v", settings.Load().SearcherThen)
	}
	if _, err := call(t, setSettingTool, `{"key":"vision","value":null}`); err != nil || settings.Load().Vision != "" {
		t.Fatalf("reset: %v %q", err, settings.Load().Vision)
	}
	if _, err := call(t, setSettingTool, `{"key":"searcherThen","value":null}`); err != nil || len(settings.Load().SearcherThen) != 0 {
		t.Fatalf("reset a list: %v %v", err, settings.Load().SearcherThen)
	}
	if got := settings.Load(); got.Theme != "dark" || !got.GroupSink {
		t.Fatalf("another setting moved: theme %q, groupSink %v", got.Theme, got.GroupSink)
	}
}

// A setting that isn't a Settings › Models choice, one hidden, one that
// doesn't exist and a value of the wrong type write nothing.
func TestSetSettingRefusals(t *testing.T) {
	home(t)
	s := settings.Load()
	s.Proxy = "http://10.0.0.1:8080"
	s.ImageTimeout = 3
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(settings.Path())
	for _, args := range []string{
		`{"key":"proxy","value":"direct"}`,
		`{"key":"redactWords","value":[]}`,
		`{"key":"redact","value":false}`,
		`{"key":"noAutoUpdate","value":true}`,
		`{"key":"theme","value":"light"}`,
		`{"key":"lan","value":true}`,
		`{"key":"nothing","value":1}`,
		`{"key":"imageTimeout","value":"soon"}`,
		`{"key":"imageTimeout","value":{"a":1}}`,
		`{"key":"groupSink","value":"maybe"}`,
		`{"key":"imageTimeout","value":-4}`,
	} {
		out, err := call(t, setSettingTool, args)
		if err == nil || !strings.Contains(err.Error(), "nothing was changed") {
			t.Errorf("%s: %q %v", args, out, err)
		}
	}
	if after, _ := os.ReadFile(settings.Path()); string(after) != string(before) {
		t.Fatalf("settings.json changed:\n%s\n%s", before, after)
	}
}

// set_agent_model moves a connected agent to one of magpie's models, as
// the Agents page's picker does, and refuses what would take it off
// magpie or reach past the picker.
func TestSetAgentModel(t *testing.T) {
	root := home(t)
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"m1", "m2"}}); err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(root, ".codex", "config.toml")
	if _, err := call(t, setAgentModelTool, `{"agent":"codex","value":"relay/m1"}`); err == nil || !strings.Contains(err.Error(), "isn't connected") {
		t.Fatalf("an agent not connected: %v", err)
	}
	if raw, _ := os.ReadFile(cfg); string(raw) != "model = \"m2\"\n" {
		t.Fatalf("Codex's config changed: %s", raw)
	}
	if err := codex(t).Connect(); err != nil {
		t.Fatal(err)
	}
	out, err := call(t, setAgentModelTool, `{"agent":"codex","value":"relay/m1"}`)
	if err != nil || codex(t).Values()["model"] != "relay/m1" {
		t.Fatalf("%s %v, model %q", out, err, codex(t).Values()["model"])
	}
	for _, args := range []string{
		`{"agent":"codex","value":""}`,
		`{"agent":"codex","value":"default"}`,
		`{"agent":"codex","value":"gpt-not-in-magpie"}`,
		`{"agent":"codex","value":"elsewhere/m9"}`,
		`{"agent":"codex","field":"api_key","value":"sk-x"}`,
		`{"agent":"nobody","value":"relay/m2"}`,
		`{"value":"relay/m2"}`,
	} {
		if out, err := call(t, setAgentModelTool, args); err == nil || !strings.Contains(err.Error(), "nothing was changed") {
			t.Errorf("%s: %q %v", args, out, err)
		}
	}
	if got := codex(t).Values()["model"]; got != "relay/m1" {
		t.Fatalf("a refusal moved the model to %q", got)
	}
	conf, err := call(t, getConfigTool, `{}`)
	if err != nil || !strings.Contains(conf, `"id": "codex"`) || !strings.Contains(conf, `"value": "relay/m1"`) {
		t.Fatalf("get_config: %v\n%s", err, conf)
	}
}

// A field the user sets in the agent itself, one a pick rewires the agent
// by and one with no picker are never set; a secret's is never shown.
func TestFieldClasses(t *testing.T) {
	for _, c := range []struct {
		f          agent.Field
		shown, set bool
	}{
		{agent.Field{Key: "model", Options: func(map[string]string) []agent.Option { return nil }}, true, true},
		{agent.Field{Key: "model_reasoning_effort", Options: func(map[string]string) []agent.Option { return nil }}, true, true},
		{agent.Field{Key: "model", Own: true, Options: func(map[string]string) []agent.Option { return nil }}, true, false},
		{agent.Field{Key: "model"}, true, false},
		{agent.Field{Key: "api_key", Options: func(map[string]string) []agent.Option { return nil }}, false, false},
		{agent.Field{Key: "model_provider_token"}, false, false},
		{agent.Field{Key: "approval_policy", Options: func(map[string]string) []agent.Option { return nil }}, false, false},
	} {
		if shownField(c.f) != c.shown || settable(c.f) != c.set {
			t.Errorf("%+v: shown %v, set %v", c.f.Key, shownField(c.f), settable(c.f))
		}
	}
}

// The gateway is given these tools when this package is linked in, as
// internal/cli links it.
func TestGivenToTheGateway(t *testing.T) {
	if _, ok := gateway.SettingsMCP.(tools); !ok {
		t.Fatalf("gateway.SettingsMCP is %T", gateway.SettingsMCP)
	}
	var names []string
	for _, x := range (tools{}).Tools() {
		names = append(names, x.(map[string]any)["name"].(string))
	}
	if !slices.Equal(names, []string{getConfigTool, listModelsTool, listSettingsTool, setSettingTool, setAgentModelTool}) {
		t.Fatalf("tools %v", names)
	}
}
