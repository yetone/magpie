package davsync

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// quietPlugins has no plugin asked in the background what it serves: the
// test says it (plugin.UseCached).
func quietPlugins(t *testing.T) {
	was := plugin.ListInBackground(false)
	t.Cleanup(func() { plugin.ListInBackground(was); plugin.UseCached(nil) })
}

// chenxiang on Discord (#7229): with Only on this device on a subscription a
// plugin serves (WorkBuddy, Trae), removing it on one computer still took it
// from the other: the plugin and its sign-ins travel apart from the provider.
// Kept on b, all three stay on b when a removes them, and none goes back to
// a; let sync again, they go up as something new.
func TestKeptHereKeepsPluginAndSignIns(t *testing.T) {
	fake := &fakeDAV{files: map[string][]byte{}, etags: map[string]string{}, dirs: map[string]bool{"/dav": true}}
	srv := httptest.NewServer(fake)
	defer srv.Close()
	cfg := Config{URL: srv.URL + "/dav/", User: "me", Password: "pw", Passphrase: "correct horse", SignIns: true}
	now := func(t *testing.T) {
		t.Helper()
		if err := Now(context.Background()); err != nil {
			t.Fatal(err)
		}
		if v := Status(); v.Error != "" {
			t.Fatal(v.Error)
		}
	}
	const wb, trae, other = "@magpie-community/opencode-workbuddy-auth", "@magpie-community/opencode-trae-auth", "@magpie-community/opencode-y-auth"
	const late = "@magpie-community/opencode-z-auth"
	quietPlugins(t)
	plugin.UseCached([]plugin.Provider{{ID: "workbuddy", Name: "WorkBuddy", Spec: wb}, {ID: "trae", Name: "Trae", Spec: trae}, {ID: "y", Name: "Y", Spec: other}})
	oldAdd, oldRemove := addPlugins, removePlugin
	t.Cleanup(func() { addPlugins, removePlugin = oldAdd, oldRemove })
	addPlugins = func(es []plugin.Entry) ([]string, map[string]string) {
		here := pluginsHere()
		for _, e := range es {
			if !slices.Contains(here, e.Spec) {
				here = append(here, e.Spec)
			}
		}
		setPlugins(t, here...)
		return nil, nil
	}
	removePlugin = func(name string) error {
		setPlugins(t, slices.DeleteFunc(pluginsHere(), func(s string) bool { return plugin.Name(s) == name })...)
		return nil
	}
	logins := func() string { return filepath.Join(settings.Dir(), "logins.json") }
	put := func(t *testing.T, file, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// WorkBuddy, moved onto its plugin and signed in on each computer (its
	// sign-in never travels), Trae, another plugin, and a Claude sign-in
	signedIn := func(t *testing.T) {
		t.Helper()
		put(t, plugin.AuthPath(), `{"workbuddy":{"type":"oauth","access":"w","refresh":"w"}}`)
		put(t, filepath.Join(settings.Dir(), "migrations.json"), `{"workbuddy":{"state":"plugin","package":"`+wb+`"}}`)
	}
	claude, _ := json.Marshal([]map[string]any{{"agent": "claude", "user": "me@x.io",
		"profile": map[string]any{"emailAddress": "me@x.io", "organizationUuid": "org"},
		"auth":    map[string]any{"claudeAiOauth": map[string]any{"accessToken": "tok-1", "refreshToken": "r-1", "expiresAt": 1}}}})
	// both sign-ins, which go and stay together here
	hasBoth := func() bool {
		b, _ := os.ReadFile(logins())
		p, _ := os.ReadFile(plugin.AuthPath())
		c, w := strings.Contains(string(b), "tok-1"), strings.Contains(string(p), "k-1")
		if c != w {
			t.Errorf("Claude's sign-in here: %v, Trae's: %v", c, w)
		}
		return c && w
	}
	a, b := newComputer(t), newComputer(t)

	a.use(t)
	signedIn(t)
	setPlugins(t, wb, trae, other)
	put(t, logins(), string(claude))
	if err := Configure(cfg); err != nil {
		t.Fatal(err)
	}
	put(t, plugin.AuthPath(), `{"workbuddy":{"type":"oauth","access":"w","refresh":"w"},"trae":{"type":"oauth","access":"k-1","refresh":"r-1"}}`)
	now(t)
	b.use(t)
	signedIn(t)
	if err := Configure(cfg); err != nil {
		t.Fatal(err)
	}
	now(t)
	if got := pluginsHere(); !slices.Equal(got, []string{wb, trae, other}) || !hasBoth() {
		t.Fatalf("b after joining: plugins %v, sign-ins %v", got, hasBoth())
	}
	a.use(t)
	now(t)

	// b keeps both on itself: nothing goes from a
	b.use(t)
	for _, id := range []string{"workbuddy", "trae", "claude"} {
		if err := provider.SetThisDevice(id, true); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := provider.PluginsKeptHere(); err != nil || !slices.Equal(got, []string{wb, trae}) {
		t.Fatalf("plugins kept with their provider: %v, %v; want WorkBuddy's and Trae's", got, err)
	}
	now(t)
	a.use(t)
	now(t)
	if got := pluginsHere(); !slices.Equal(got, []string{wb, trae, other}) || !hasBoth() {
		t.Fatalf("a after b kept them: plugins %v, sign-ins %v", got, hasBoth())
	}

	// a removes them all: only the plugin of no kept provider goes from b
	setPlugins(t)
	put(t, logins(), `[]`)
	put(t, plugin.AuthPath(), `{}`)
	now(t)
	b.use(t)
	plan, err := Preview(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(plan.PluginsGone, []string{other}) {
		t.Fatalf("the preview takes %v from b, want only %s", plan.PluginsGone, other)
	}
	now(t)
	if got := pluginsHere(); !slices.Equal(got, []string{wb, trae}) || !hasBoth() {
		t.Fatalf("b after a removed them: plugins %v, sign-ins %v", got, hasBoth())
	}
	// a plugin added on b goes up without them, and they stay on b
	setPlugins(t, wb, trae, late)
	for range 2 {
		now(t)
		if got := pluginsHere(); !slices.Equal(got, []string{wb, trae, late}) || !hasBoth() {
			t.Fatalf("b after adding one more: plugins %v, sign-ins %v", got, hasBoth())
		}
	}
	a.use(t)
	now(t)
	if got := pluginsHere(); !slices.Equal(got, []string{late}) || hasBoth() {
		t.Fatalf("b's went back to a: plugins %v, sign-ins %v", got, hasBoth())
	}

	// b lets them sync again: they go up, and aren't taken off b
	b.use(t)
	for _, id := range []string{"workbuddy", "trae", "claude"} {
		if err := provider.SetThisDevice(id, false); err != nil {
			t.Fatal(err)
		}
	}
	now(t)
	if got := pluginsHere(); !slices.Equal(got, []string{wb, trae, late}) || !hasBoth() {
		t.Fatalf("b after letting them sync: plugins %v, sign-ins %v", got, hasBoth())
	}
	a.use(t)
	now(t)
	if got := pluginsHere(); !slices.Equal(got, []string{late, wb, trae}) || !hasBoth() {
		t.Fatalf("a after b let them sync: plugins %v, sign-ins %v", got, hasBoth())
	}
}

// A plugin added from a folder goes round in its own way (locals.go): the
// copy on b that serves a provider kept on b stays when a removes it, and
// so does each while what the plugins serve isn't known. It doesn't go back
// up, not even once its provider syncs again.
func TestKeptHereKeepsLocalPlugin(t *testing.T) {
	d := newLocalsDAV(t)
	quietPlugins(t)
	a := d.computer(d.cfg)
	for _, n := range []string{"greeter", "other"} {
		src := filepath.Join(string(a), "work", n)
		writePlugin(t, src, map[string]string{"package.json": `{"name":"` + n + `","main":"index.ts"}`, "index.ts": n})
		addLocal(t, src, nil)
	}
	d.sync(a)
	b, c := d.computer(d.cfg), d.computer(d.cfg)
	d.sync(c)
	d.sync(b)
	names := func() []string {
		var out []string
		for _, e := range plugin.Load().Plugins {
			s, err := os.ReadFile(filepath.Join(e.Spec, "index.ts"))
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, string(s))
		}
		slices.Sort(out)
		return out
	}
	if got := names(); !slices.Equal(got, []string{"greeter", "other"}) {
		t.Fatalf("b has %v", got)
	}
	// b and c each keep the plugin's provider; c doesn't know yet what its
	// plugins serve
	keep := func(pc computer) {
		t.Helper()
		pc.use(t)
		if err := os.WriteFile(provider.Path(), []byte(`{"providers":[{"id":"greet","thisDevice":true}]}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	keep(c)
	keep(b)
	var listed []plugin.Provider
	for _, e := range plugin.Load().Plugins {
		if s, _ := os.ReadFile(filepath.Join(e.Spec, "index.ts")); string(s) == "greeter" {
			listed = append(listed, plugin.Provider{ID: "greet", Spec: e.Spec})
		}
	}

	a.use(t)
	for _, n := range []string{"greeter", "other"} {
		removeLocal(t, filepath.Join(string(a), "work", n))
	}
	d.sync(a)
	plugin.UseCached(nil)
	d.sync(c)
	if got := names(); !slices.Equal(got, []string{"greeter", "other"}) {
		t.Fatalf("c has %v, want both while which one serves its provider isn't known", got)
	}
	plugin.UseCached(listed)
	for range 2 {
		d.sync(b)
		if got := names(); !slices.Equal(got, []string{"greeter"}) {
			t.Fatalf("b has %v after a removed both, want the one its provider needs", got)
		}
	}

	b.use(t)
	if err := os.WriteFile(provider.Path(), []byte(`{"providers":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	d.sync(b)
	if got := names(); !slices.Equal(got, []string{"greeter"}) {
		t.Fatalf("b has %v once its provider syncs again", got)
	}
	if got := d.records(pluginExt); len(got) != 0 {
		t.Errorf("it went back up: %v", got)
	}
	d.sync(a)
	if got := names(); len(got) != 0 {
		t.Errorf("a has %v again", got)
	}
}
