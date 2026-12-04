package library

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// jxqdeyouxiang on X: a Claude plugin's update was only in its sheet, and
// said nothing of whether anything changed. A check tells which plugins
// changed at their sources, as the skills' does, and an update that
// fetched the same files says so.
func TestPluginCheckFindsAChangeAtItsSource(t *testing.T) {
	h := sandbox(t)
	pluginAgents(t, h)
	pluginsCheckedAt.Store(0)
	t.Cleanup(func() { pluginsCheckedAt.Store(0) })
	src := filepath.Join(t.TempDir(), "acme")
	writePlugin(t, src)
	ok(t)(InstallPlugins(src, nil, []string{"claude"}))

	if v := View0(t); !v.PluginCheckDue || v.Plugins[0].Check != nil {
		t.Fatalf("never checked: due %v, check %+v", v.PluginCheckDue, v.Plugins[0].Check)
	}
	got, err := CheckPlugins()
	if err != nil || len(got) != 1 || got[0].Status != "current" {
		t.Fatalf("unchanged source: %v %+v", err, got)
	}
	v := View0(t)
	if v.PluginCheckDue || v.Plugins[0].Check == nil || v.Plugins[0].Check.Status != "current" {
		t.Fatalf("after a check: due %v, check %+v", v.PluginCheckDue, v.Plugins[0].Check)
	}
	pluginsCheckedAt.Store(time.Now().Add(-checkEvery - time.Minute).UnixNano())
	if !View0(t).PluginCheckDue {
		t.Errorf("a check older than %v is due again", checkEvery)
	}

	// updated with the same files: nothing new, and said so
	res := ok(t)(UpdatePlugin("acme-kit"))
	if !slices.Contains(res.Current, "acme-kit") {
		t.Fatalf("an update that fetched the same files says it is current: %+v", res.Current)
	}

	write(t, filepath.Join(src, "commands/review.md"), "Review it\n")
	if got, _ := CheckPlugins(); got[0].Status != "update" {
		t.Fatalf("a new command at its source: %+v", got)
	}
	if c := View0(t).Plugins[0].Check; c == nil || c.Status != "update" {
		t.Fatalf("the page sees the update: %+v", c)
	}
	res = ok(t)(UpdatePlugins([]string{"acme-kit"}))
	if !slices.Equal(res.Updated, []string{"acme-kit"}) || len(res.Current) != 0 {
		t.Fatalf("updated with new files: %+v", res)
	}
	if c := View0(t).Plugins[0].Check; c != nil {
		t.Errorf("an update forgets the check that found it: %+v", c)
	}
	if got, _ := CheckPlugins(); got[0].Status != "current" {
		t.Fatalf("after the update: %+v", got)
	}

	// a source gone can't be told: unknown, with why
	if err := os.RemoveAll(src); err != nil {
		t.Fatal(err)
	}
	if got, _ := CheckPlugins(); got[0].Status != "unknown" || got[0].Error == "" {
		t.Fatalf("a source gone: %+v", got)
	}
	if res, err := UpdatePlugins(nil); err != nil || len(res.Unupdated) != 1 || len(res.Updated) != 0 {
		t.Fatalf("update all with its source gone: %v %+v", err, res)
	}
}

// A plugin installed before its hash was kept is compared with its folder
// in the library, and each plugin of a marketplace by its own folder.
func TestPluginCheckWithoutAHashAndInAMarketplace(t *testing.T) {
	h := sandbox(t)
	pluginAgents(t, h)
	t.Cleanup(func() { pluginsCheckedAt.Store(0) })
	mk := filepath.Join(t.TempDir(), "market")
	write(t, filepath.Join(mk, ".claude-plugin/marketplace.json"), `{"name":"m","plugins":[
	  {"name":"one","source":"./plugins/one"},
	  {"name":"two","source":"./plugins/two"}]}`)
	write(t, filepath.Join(mk, "plugins/one/skills/a/SKILL.md"), "---\nname: a\ndescription: A\n---\nA\n")
	write(t, filepath.Join(mk, "plugins/two/skills/b/SKILL.md"), "---\nname: b\ndescription: B\n---\nB\n")
	ok(t)(InstallPlugins(mk, []string{"one", "two"}, []string{"claude"}))
	ok(t)(change(func(l *Library) error {
		for _, b := range l.Plugins {
			b.Hash = ""
		}
		return nil
	}))

	// what installing its dependencies writes in its folder is no change
	// at its source
	write(t, filepath.Join(Dir(), "plugins", "one", "node_modules", "x", "index.js"), "x\n")
	write(t, filepath.Join(mk, "plugins/two/skills/b/SKILL.md"), "---\nname: b\ndescription: B\n---\nB, better\n")
	got, err := CheckPlugins()
	if err != nil || len(got) != 2 || got[0].Name != "one" || got[0].Status != "current" || got[1].Status != "update" {
		t.Fatalf("one unchanged, two changed: %v %+v", err, got)
	}
	res := ok(t)(UpdatePlugins(nil))
	if !slices.Equal(res.Updated, []string{"one", "two"}) {
		t.Fatalf("update all: %+v", res)
	}
}
