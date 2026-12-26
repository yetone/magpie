package pii

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/plugin"
)

// A privacyRules plugin is a rule pack: its categories are listed and its
// launcher runs without a weights path, giving the labels those
// categories name.
func TestRulePackCategories(t *testing.T) {
	dir := t.TempDir()
	pkg := map[string]any{
		"name": "rules-test", "version": "1.0.0",
		"magpie": map[string]any{"privacyRules": map[string]any{
			"command": rulesExe, "name": "Rules",
			"categories": []any{
				map[string]any{"id": "uscc", "name": "USCC", "label": "USCC"},
				map[string]any{"id": "plate", "name": "Plate", "label": "PLATE", "on": true},
			},
		}},
	}
	copySelf(t, dir, rulesExe)
	b, _ := json.Marshal(pkg)
	if err := os.WriteFile(filepath.Join(dir, "package.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(t.TempDir(), "log")
	t.Setenv(fakeVar, "rules")
	t.Setenv(fakeLog, logPath)
	t.Setenv(fakeLabel, "USCC")
	setPluginModels(t, dir, false)
	t.Cleanup(func() {
		os.Remove(plugin.ListPath())
		for _, p := range RulePacks() {
			if p.model != nil {
				p.model.Stop()
			}
		}
	})

	p := findRulePack(t, "plugin:rules-test")
	if p.Name.Pick("en") != "Rules" || len(p.Categories) != 2 {
		t.Fatalf("pack %q with %+v", p.Name.Pick("en"), p.Categories)
	}
	if !strings.HasSuffix(p.Categories[0].ID, ":uscc") || p.Categories[0].On || !p.Categories[1].On {
		t.Fatalf("categories %+v", p.Categories)
	}
	if p.Covers(map[string]bool{p.Categories[0].ID: false, p.Categories[1].ID: false}) {
		t.Fatal("both categories are off, so the pack is not on")
	}
	m := p.Model()
	if !m.Installed() {
		t.Fatalf("a rule pack without weights isn't installed: %+v", m.Now())
	}
	got, err := m.Find(context.Background(), []string{"hi Alice"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || len(got[0]) != 1 || got[0][0].Label != "USCC" {
		t.Fatalf("found %+v", got)
	}
	if n := countLines(t, logPath, "model "); n != 1 || !strings.Contains(readFile(logPath), "model \n") {
		t.Fatalf("the launcher was given a weights argument:\n%s", readFile(logPath))
	}
}

// A rule pack whose launcher can't start is an error, never a silent pass:
// the request is held back (gwmw.Safely) instead of going out unmasked.
func TestRulePackLauncherFailureIsAnError(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "rules")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	pkg := map[string]any{
		"name": "rules-fail", "version": "1.0.0",
		"magpie": map[string]any{"privacyRules": map[string]any{
			"command": "rules", "name": "Rules",
			"categories": []any{map[string]any{"id": "uscc", "name": "USCC", "label": "USCC"}},
		}},
	}
	b, _ := json.Marshal(pkg)
	if err := os.WriteFile(filepath.Join(dir, "package.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
	setPluginModels(t, dir, false)
	t.Cleanup(func() {
		os.Remove(plugin.ListPath())
		for _, p := range RulePacks() {
			if p.model != nil {
				p.model.Stop()
			}
		}
	})

	p := findRulePack(t, "plugin:rules-fail")
	if _, err := p.Model().Find(context.Background(), []string{"hi Alice"}); err == nil {
		t.Fatal("a launcher that exits without a word is not an error")
	}
}

// Turning a rule pack's plugin off stops its launcher now, not at the
// next request, as a local model's plugin off does.
func TestRulePackStopsWhenItsPluginIsOff(t *testing.T) {
	dir := t.TempDir()
	pkg := map[string]any{
		"name": "rules-stop", "version": "1.0.0",
		"magpie": map[string]any{"privacyRules": map[string]any{
			"command": rulesExe, "name": "Rules",
			"categories": []any{map[string]any{"id": "uscc", "name": "USCC", "label": "USCC"}},
		}},
	}
	copySelf(t, dir, rulesExe)
	b, _ := json.Marshal(pkg)
	if err := os.WriteFile(filepath.Join(dir, "package.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(t.TempDir(), "log")
	t.Setenv(fakeVar, "rules")
	t.Setenv(fakeLog, logPath)
	t.Setenv(fakeLabel, "USCC")
	setPluginModels(t, dir, false)
	t.Cleanup(func() {
		os.Remove(plugin.ListPath())
		for _, p := range RulePacks() {
			if p.model != nil {
				p.model.Stop()
			}
		}
	})

	p := findRulePack(t, "plugin:rules-stop")
	if _, err := p.Model().Find(context.Background(), []string{"hi Alice"}); err != nil {
		t.Fatal(err)
	}
	running := func() bool {
		p.model.runner.mu.Lock()
		defer p.model.runner.mu.Unlock()
		return p.model.runner.h != nil
	}
	if !running() {
		t.Fatal("the launcher didn't start for the test to stop")
	}
	setPluginModels(t, dir, true)
	got := RulePacks()
	var off *RulePack
	for _, p := range got {
		if p.ID == "plugin:rules-stop" {
			off = p
		}
	}
	if off == nil || !off.Off || off.Covers(nil) {
		t.Fatalf("packs while the plugin is off: %+v", got)
	}
	if running() {
		t.Fatal("the launcher still runs after its plugin was turned off")
	}
}

func findRulePack(t *testing.T, id string) *RulePack {
	t.Helper()
	for _, p := range RulePacks() {
		if p.ID == id {
			return p
		}
	}
	t.Fatalf("no rule pack %q in %+v", id, RulePacks())
	return nil
}

// rulesExe is the launcher file the tests' rule packs name. A rule pack's
// command is the exact file inside the plugin, and Windows runs a file only
// by an executable extension, so a Windows pack names rules.exe.
var rulesExe = launcherName("rules")

func launcherName(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}

// copySelf writes this test binary to dir/name and makes it executable:
// the rule pack's launcher must be a file inside the plugin.
func copySelf(t *testing.T, dir, name string) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), data, 0o755); err != nil {
		t.Fatal(err)
	}
	// Before dir goes: Windows doesn't delete a program that runs.
	t.Cleanup(func() {
		rulePacks.Lock()
		list := rulePacks.list
		rulePacks.Unlock()
		stopRulePacks(list)
	})
}
