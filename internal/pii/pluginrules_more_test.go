package pii

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/redact"
)

func resetRulePacks(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		os.Remove(plugin.ListPath())
		rulePacks.Lock()
		list := rulePacks.list
		rulePacks.stamp, rulePacks.list = "", nil
		rulePacks.loadFailed, rulePacks.loadErr = false, ""
		rulePacks.ver++
		rulePacks.Unlock()
		ruleWatch.Lock()
		ruleWatch.at, ruleWatch.key, ruleWatch.stamp = time.Time{}, "", ""
		ruleWatch.Unlock()
		stopRulePacks(list)
	})
}

// stopRulePacks ends the helpers of list, and waits until they have.
func stopRulePacks(list []*RulePack) {
	seen := map[*externalModel]bool{}
	for _, p := range list {
		if p.model != nil && !seen[p.model] {
			seen[p.model] = true
			p.model.Stop()
		}
	}
}

func expireRuleWatch() {
	ruleWatch.Lock()
	ruleWatch.at = time.Time{}
	ruleWatch.Unlock()
}

func writeRulePlugins(t *testing.T, entries ...plugin.Entry) {
	t.Helper()
	if entries == nil {
		entries = []plugin.Entry{}
	}
	b, err := json.Marshal(plugin.List{Plugins: entries})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(plugin.ListPath()), 0o700); err != nil {
		t.Fatal(err)
	}
	before := plugin.ListStamp()
	for plugin.ListStamp() == before {
		if err := os.WriteFile(plugin.ListPath(), b, 0o600); err != nil {
			t.Fatal(err)
		}
		if plugin.ListStamp() == before {
			time.Sleep(10 * time.Millisecond)
		}
	}
}

func writeRulePackage(t *testing.T, dir, name, command string, labels ...string) {
	t.Helper()
	var cats []any
	for _, label := range labels {
		cats = append(cats, map[string]any{
			"id": labelToCategory(label), "name": label, "label": label, "on": true,
		})
	}
	pkg := map[string]any{
		"name": name, "version": "1.0.0",
		"magpie": map[string]any{"privacyRules": map[string]any{
			"command": command, "name": name, "categories": cats,
		}},
	}
	b, err := json.Marshal(pkg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "package.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func labelToCategory(label string) string {
	switch label {
	case "USCC":
		return "uscc"
	default:
		return "cat"
	}
}

func writeSelfRuleLauncher(t *testing.T, dir, name string) {
	t.Helper()
	copySelf(t, dir, name)
}

func TestRulePackIgnoresUnrelatedPlugins(t *testing.T) {
	resetRulePacks(t)
	file := filepath.Join(t.TempDir(), "local.hooks.ts")
	dir := t.TempDir()
	for name, body := range map[string]string{file: "export default {}", filepath.Join(dir, "package.json"): `{"name":`} {
		if err := os.WriteFile(name, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeRulePlugins(t, plugin.Entry{Spec: file}, plugin.Entry{Spec: dir})
	for _, pack := range RulePacks() {
		if !pack.Off {
			t.Fatalf("an unrelated plugin would affect masking: %+v", pack)
		}
	}
}

func TestRulePackUnreadableInputs(t *testing.T) {
	for _, variant := range []string{"removed", "file", "null", "bad rules", "held"} {
		t.Run(variant, func(t *testing.T) {
			resetRulePacks(t)
			dir := filepath.Join(t.TempDir(), "pack")
			writeRulePackage(t, dir, "rules-broken", "detect", "USCC")
			if err := os.WriteFile(filepath.Join(dir, "detect"), []byte("one"), 0o755); err != nil {
				t.Fatal(err)
			}
			writeRulePlugins(t, plugin.Entry{Spec: dir})
			pack := findRulePack(t, "plugin:rules-broken")
			if pack.Err() != nil || pack.model == nil {
				t.Fatalf("initial pack: %+v", pack)
			}
			switch variant {
			case "removed", "file":
				if err := os.Rename(dir, dir+".old"); err != nil {
					t.Fatal(err)
				}
				if variant == "file" {
					if err := os.WriteFile(dir, []byte("file"), 0o644); err != nil {
						t.Fatal(err)
					}
				}
			case "null", "bad rules":
				body := `null`
				if variant == "bad rules" {
					body = `{"magpie":{"privacyRules":42}}`
				}
				if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(body), 0o644); err != nil {
					t.Fatal(err)
				}
			case "held":
				release, finished := make(chan struct{}), make(chan struct{})
				defer func() { close(release); <-finished }()
				if _, err := plugin.OnPath(dir, "hold", func() (string, error) {
					defer close(finished)
					<-release
					return "", nil
				}); !errors.Is(err, plugin.ErrPathHeld) {
					t.Fatalf("expected a held path, got %v", err)
				}
			}
			expireRuleWatch()
			broken := findRulePack(t, pack.ID)
			if broken.Err() == nil || !broken.Covers(nil) || !pack.model.retired.Load() {
				t.Fatalf("original pack still usable or silently removed: %+v", broken)
			}
			if _, err := broken.Model().Find(t.Context(), []string{"example"}); err == nil {
				t.Fatal("active rule pack returned no error")
			}
		})
	}
}

func TestRulePackSameSizeRewriteAndMidBuildEdit(t *testing.T) {
	resetRulePacks(t)
	dir := t.TempDir()
	writeRulePackage(t, dir, "rules-changing", "detect", "USCC")
	path := filepath.Join(dir, "detect")
	write := func(body string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
		stamp := time.Unix(1000, 0)
		if err := os.Chtimes(path, stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}
	write("one")
	writeRulePlugins(t, plugin.Entry{Spec: dir})
	first := findRulePack(t, "plugin:rules-changing")
	write("two")
	expireRuleWatch()
	second := findRulePack(t, first.ID)
	if first.Err() != nil || second.Err() != nil || first.Generation() == second.Generation() || !first.model.retired.Load() {
		t.Fatal("a same-size rewrite with the original mtime kept the old generation")
	}
	previous := afterRulePackBuild
	t.Cleanup(func() { afterRulePackBuild = previous })
	builds := 0
	afterRulePackBuild = func() {
		builds++
		write(strings.Repeat("x", builds+5))
	}
	write("changed")
	expireRuleWatch()
	broken := RulePacks()
	if builds != rulePackRefreshTries || len(broken) != 1 || broken[0].Err() == nil || !broken[0].Covers(nil) || !second.model.retired.Load() {
		t.Fatalf("published changing files after %d attempts: %+v", builds, broken)
	}
	afterRulePackBuild = previous
	if fixed := findRulePack(t, first.ID); fixed.Err() != nil || fixed.Generation() == second.Generation() {
		t.Fatalf("stable pack did not recover: %+v", fixed)
	}
}

// A plugin without privacy rules turned on or off, added, removed or edited
// while the packs are built says nothing about them. Taken for a change of
// the rules, it left every request masked by a pack that can't be read, and
// none was sent (#12054).
func TestRulePackOtherPluginChangesMidBuild(t *testing.T) {
	resetRulePacks(t)
	rules, other, third := t.TempDir(), t.TempDir(), t.TempDir()
	writeRulePackage(t, rules, "rules-steady", "detect", "USCC")
	if err := os.WriteFile(filepath.Join(rules, "detect"), []byte("one"), 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(other, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("package.json", `{"name":"other","version":"1.0.0"}`)
	list := []plugin.Entry{{Spec: other}, {Spec: rules}}
	writeRulePlugins(t, list...)
	want := findRulePack(t, "plugin:rules-steady").Generation()

	was := afterRulePackBuild
	t.Cleanup(func() { afterRulePackBuild = was })
	builds := 0
	for _, c := range []struct {
		name string
		do   func()
	}{
		{"turned off and on", func() {
			list[0].Off = !list[0].Off
			writeRulePlugins(t, list...)
		}},
		{"edited", func() {
			write("package.json", fmt.Sprintf(`{"name":"other","version":"1.0.%d"}`, builds))
			write("index.js", strings.Repeat("x", builds))
			writeRulePlugins(t, list...)
		}},
		{"half written", func() {
			write("package.json", `{"name":"oth`+strings.Repeat("e", builds))
			writeRulePlugins(t, list...)
		}},
		{"one added", func() { writeRulePlugins(t, append([]plugin.Entry{{Spec: third}}, list...)...) }},
		{"removed", func() { writeRulePlugins(t, list[1]) }},
	} {
		t.Run(c.name, func(t *testing.T) {
			afterRulePackBuild = was
			writeRulePlugins(t, list...)
			RulePacks()
			writeRulePlugins(t, append(slices.Clone(list), plugin.Entry{Spec: "not-installed"})...)
			before := builds
			afterRulePackBuild = func() { builds++; c.do() }
			got := RulePacks()
			if builds != before+1 {
				t.Errorf("built %d times, want once", builds-before)
			}
			if len(got) != 1 || got[0].Err() != nil || got[0].Generation() != want {
				t.Fatalf("the rules changed with another plugin: %+v", got)
			}
			// and with nothing changed since, the next request has them as
			// they are
			RulePacks()
			if builds != before+1 {
				t.Errorf("the next request built them %d times more", builds-before-1)
			}
		})
	}
}

// The plugin of the rules turned off, or one with rules added, is a change
// of them: what was built from the list before is never handed out.
func TestRulePackRulesPluginChangesMidBuild(t *testing.T) {
	resetRulePacks(t)
	rules, more := t.TempDir(), t.TempDir()
	for dir, name := range map[string]string{rules: "rules-steady", more: "rules-more"} {
		writeRulePackage(t, dir, name, "detect", "USCC")
		if err := os.WriteFile(filepath.Join(dir, "detect"), []byte("one"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	was := afterRulePackBuild
	t.Cleanup(func() { afterRulePackBuild = was })
	for name, next := range map[string][]plugin.Entry{
		"turned off":           {{Spec: rules, Off: true}},
		"another with rules":   {{Spec: rules}, {Spec: more}},
		"other options of its": {{Spec: rules, Options: map[string]any{"a": 1.0}}},
	} {
		t.Run(name, func(t *testing.T) {
			afterRulePackBuild = was
			writeRulePlugins(t, plugin.Entry{Spec: rules})
			if p := findRulePack(t, "plugin:rules-steady"); p.Err() != nil {
				t.Fatal(p.Err())
			}
			writeRulePlugins(t, plugin.Entry{Spec: rules}, plugin.Entry{Spec: "not-installed"})
			builds := 0
			afterRulePackBuild = func() {
				if builds++; builds == 1 {
					writeRulePlugins(t, next...)
				}
			}
			got := RulePacks()
			if builds != 2 {
				t.Errorf("built %d times, want twice", builds)
			}
			on := 0
			for _, p := range got {
				if p.Err() != nil {
					t.Error(p.Err())
				}
				if !p.Off {
					on++
				}
			}
			want := 0
			for _, e := range next {
				if !e.Off {
					want++
				}
			}
			if on != want {
				t.Errorf("%d packs on, want %d: %+v", on, want, got)
			}
		})
	}
}

func TestRulePackWalkBounds(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "nested", "more"), 0o755); err != nil {
		t.Fatal(err)
	}
	visit := func(string, string, fs.FileInfo, string, string) error { return nil }
	if err := walkRuleTreeLimited(dir, 2, 2, visit); err != nil {
		t.Fatal(err)
	}
	if err := walkRuleTreeLimited(dir, 1, 2, visit); err == nil || !strings.Contains(err.Error(), "entries") {
		t.Fatalf("entry limit: %v", err)
	}
	if err := walkRuleTreeLimited(dir, 2, 1, visit); err == nil || !strings.Contains(err.Error(), "deeper") {
		t.Fatalf("depth limit: %v", err)
	}
	path := filepath.Join(dir, "data")
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(path, ruleBytesMax+1); err != nil {
		t.Fatal(err)
	}
	if _, err := ruleDirStamp(dir); err == nil || !strings.Contains(err.Error(), "bytes") {
		t.Fatalf("watch size limit: %v", err)
	}
	if _, err := launcherDigest(dir); err == nil || !strings.Contains(err.Error(), "bytes") {
		t.Fatalf("launcher size limit: %v", err)
	}
}

func TestRulePackWriteFailureRetriesOnce(t *testing.T) {
	for _, variant := range []string{"first", "both"} {
		t.Run(variant, func(t *testing.T) {
			resetRulePacks(t)
			dir := t.TempDir()
			copySelf(t, dir, rulesExe)
			writeRulePackage(t, dir, "rules-write", rulesExe, "USCC")
			writeRulePlugins(t, plugin.Entry{Spec: dir})
			t.Setenv(fakeVar, "rules")
			t.Setenv(fakeLabel, "USCC")
			start := startExternalHelper
			t.Cleanup(func() { startExternalHelper = start })
			starts := 0
			startExternalHelper = func(launch externalLaunch, stop <-chan struct{}) (*helper, error) {
				starts++
				process, err := start(launch, stop)
				if err == nil && (starts == 1 || variant == "both") {
					process.kill()
				}
				return process, err
			}
			pack := findRulePack(t, "plugin:rules-write")
			found, err := pack.Model().Find(t.Context(), []string{"hi Alice"})
			if starts != 2 || (err != nil) != (variant == "both") || err == nil && (len(found) != 1 || len(found[0]) != 1) {
				t.Fatalf("after %d starts, got %+v, %v", starts, found, err)
			}
		})
	}
}

// A launcher outside the plugin's folder, by an escaping path, an absolute
// path, a missing file or a symlink, is a broken pack and fails closed.
func TestRulePackInvalidLauncherFailsClosed(t *testing.T) {
	for _, kind := range []string{"escaping", "absolute", "missing", "symlink"} {
		t.Run(kind, func(t *testing.T) {
			resetRulePacks(t)
			dir := t.TempDir()
			outside := filepath.Join(t.TempDir(), launcherName("outside-rules"))
			writeSelfRuleLauncher(t, filepath.Dir(outside), filepath.Base(outside))
			command := rulesExe
			switch kind {
			case "escaping":
				command = "../" + filepath.Base(outside)
				writeSelfRuleLauncher(t, dir, "keep")
			case "absolute":
				command = outside
				writeSelfRuleLauncher(t, dir, "keep")
			case "missing":
				writeSelfRuleLauncher(t, dir, "keep")
			case "symlink":
				if err := os.Symlink(outside, filepath.Join(dir, rulesExe)); err != nil {
					t.Skipf("symlink not available: %v", err)
				}
			}
			writeRulePackage(t, dir, "bad-rules-"+kind, command, "USCC")
			writeRulePlugins(t, plugin.Entry{Spec: dir})
			p := findRulePack(t, "plugin:bad-rules-"+kind)
			if p.Err() == nil || !p.Covers(nil) {
				t.Fatalf("invalid launcher: err %v, covers %v", p.Err(), p.Covers(nil))
			}
			if _, err := p.Model().Find(context.Background(), []string{"hi Alice"}); err == nil {
				t.Fatal("invalid launcher was not an error")
			}
		})
	}
}

// The pack only accepts the labels its categories declare: another label
// from a misbehaving launcher is an invalid response, not silently dropped.
func TestRulePackRejectsUndeclaredLabel(t *testing.T) {
	resetRulePacks(t)
	dir := t.TempDir()
	writeSelfRuleLauncher(t, dir, rulesExe)
	writeRulePackage(t, dir, "rules-exact-labels", rulesExe, "USCC")
	t.Setenv(fakeVar, "rules")
	t.Setenv(fakeLabel, "PERSON")
	writeRulePlugins(t, plugin.Entry{Spec: dir})
	p := findRulePack(t, "plugin:rules-exact-labels")
	if _, err := p.Model().Find(context.Background(), []string{"hi Alice"}); err == nil {
		t.Fatal("a span with an undeclared label was accepted")
	}
}

// Removing a rule pack retires its switches and stops the launcher before
// RulePacks returns; the retired pack still names its labels but covers
// nothing.
func TestRulePackRetiresAndStopsOnRemove(t *testing.T) {
	resetRulePacks(t)
	dir := t.TempDir()
	writeSelfRuleLauncher(t, dir, rulesExe)
	writeRulePackage(t, dir, "rules-remove", rulesExe, "USCC")
	t.Setenv(fakeVar, "rules")
	t.Setenv(fakeLabel, "USCC")
	writeRulePlugins(t, plugin.Entry{Spec: dir})
	p := findRulePack(t, "plugin:rules-remove")
	if _, err := p.Model().Find(context.Background(), []string{"hi Alice"}); err != nil {
		t.Fatal(err)
	}
	if p.model.runner.h == nil {
		t.Fatal("the launcher did not start")
	}
	writeRulePlugins(t)
	after := findRulePack(t, "plugin:rules-remove")
	if !after.Off || after.Covers(nil) || !p.model.retired.Load() {
		t.Fatalf("after removal: off %v, covers %v, old retired %v", after.Off, after.Covers(nil), p.model.retired.Load())
	}
	p.model.runner.mu.Lock()
	running := p.model.runner.h != nil
	p.model.runner.mu.Unlock()
	if running {
		t.Fatal("the removed pack's launcher still runs")
	}
}

// A category collision between two active packs fails both closed and
// stops the launcher already running; an off copy does not collide.
func TestRulePackConflictStopsRunningLauncher(t *testing.T) {
	resetRulePacks(t)
	one, two := t.TempDir(), t.TempDir()
	writeSelfRuleLauncher(t, one, rulesExe)
	writeSelfRuleLauncher(t, two, rulesExe)
	writeRulePackage(t, one, "rules-conflict", rulesExe, "USCC")
	writeRulePackage(t, two, "rules-conflict", rulesExe, "USCC")
	t.Setenv(fakeVar, "rules")
	t.Setenv(fakeLabel, "USCC")
	writeRulePlugins(t, plugin.Entry{Spec: one})
	p := findRulePack(t, "plugin:rules-conflict")
	if _, err := p.Model().Find(context.Background(), []string{"hi Alice"}); err != nil {
		t.Fatal(err)
	}

	writeRulePlugins(t, plugin.Entry{Spec: one}, plugin.Entry{Spec: two})
	conflict := findRulePack(t, "plugin:rules-conflict")
	if conflict.Err() == nil || !conflict.Covers(nil) {
		t.Fatalf("conflicting pack %s: err %v, covers %v", conflict.ID, conflict.Err(), conflict.Covers(nil))
	}
	if _, err := conflict.Model().Find(context.Background(), []string{"hi Alice"}); err == nil {
		t.Fatalf("conflicting pack %s did not fail closed", conflict.ID)
	}
	if !p.model.retired.Load() {
		t.Fatal("the previously running pack was not retired on collision")
	}
	p.model.runner.mu.Lock()
	running := p.model.runner.h != nil
	p.model.runner.mu.Unlock()
	if running {
		t.Fatal("the launcher kept running after a collision")
	}

	// an off copy does not collide with the active pack
	writeRulePlugins(t, plugin.Entry{Spec: one}, plugin.Entry{Spec: two, Off: true})
	var active, off *RulePack
	for _, pack := range RulePacks() {
		if pack.ID != "plugin:rules-conflict" {
			continue
		}
		if pack.Off {
			off = pack
		} else {
			active = pack
		}
	}
	if active == nil || active.Err() != nil || off == nil || !off.Off {
		t.Fatalf("off copy caused a conflict: active %+v, off %+v", active, off)
	}
}

// A symlink inside the plugin starts while it resolves inside, and is
// rejected before the next start once it points outside.
func TestRulePackSymlinkRecheckedBeforeStart(t *testing.T) {
	resetRulePacks(t)
	dir := t.TempDir()
	outsideDir := t.TempDir()
	inside, outside := launcherName("real-rules"), launcherName("outside-rules")
	writeSelfRuleLauncher(t, dir, inside)
	writeSelfRuleLauncher(t, outsideDir, outside)
	link := filepath.Join(dir, rulesExe)
	if err := os.Symlink(inside, link); err != nil {
		t.Skipf("symlink not available: %v", err)
	}
	writeRulePackage(t, dir, "rules-symlink", rulesExe, "USCC")
	logPath := filepath.Join(t.TempDir(), "log")
	t.Setenv(fakeVar, "rules")
	t.Setenv(fakeLabel, "USCC")
	t.Setenv(fakeLog, logPath)
	writeRulePlugins(t, plugin.Entry{Spec: dir})
	p := findRulePack(t, "plugin:rules-symlink")
	m := p.Model()
	if _, err := m.Find(context.Background(), []string{"hi Alice"}); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outsideDir, outside), link); err != nil {
		t.Skipf("symlink not available: %v", err)
	}
	if _, err := m.Find(context.Background(), []string{"second Alice"}); err == nil {
		t.Fatal("a launcher symlink pointing outside the plugin was started")
	}
	if starts := countLines(t, logPath, "start "); starts != 1 {
		t.Fatalf("launcher started %d times, want 1: the outside link was run", starts)
	}
}

// Rule data beside the launcher is part of the pack's build: changing it
// changes the generation, so fingerprints and sent caches cannot reuse
// results from the old rules.
func TestRulePackGenerationCoversRuleData(t *testing.T) {
	dir := t.TempDir()
	writeSelfRuleLauncher(t, dir, rulesExe)
	writeRulePackage(t, dir, "rules-generation", rulesExe, "USCC")
	if err := os.WriteFile(filepath.Join(dir, "rules.json"), []byte(`["first"]`), 0o644); err != nil {
		t.Fatal(err)
	}
	info, err := plugin.ReadPrivacyInfo(dir)
	if err != nil {
		t.Fatal(err)
	}
	entry := plugin.Entry{Spec: dir}
	first, err := buildRulePack(entry, info, "rules-generation", "plugin:rules-generation", nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if first.model != nil {
			first.model.Stop()
		}
	})
	d1, err := launcherDigest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "rules.json"), []byte(`["second"]`), 0o644); err != nil {
		t.Fatal(err)
	}
	d2, err := launcherDigest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if d1 == d2 {
		t.Fatal("changing a rule data file did not change the launcher digest")
	}
	second, err := buildRulePack(entry, info, "rules-generation", "plugin:rules-generation", first)
	if err != nil {
		t.Fatal(err)
	}
	if second.model != nil {
		t.Cleanup(second.model.Stop)
	}
	if first.Generation() == second.Generation() || second.model == first.model {
		t.Fatalf("changed rule data reused the old build: %q vs %q", first.Generation(), second.Generation())
	}
}

// The live watch covers hidden folders and symlinked folders inside the
// plugin as well as the launcher, so editing their rule data rebuilds the
// pack and stops the old detector.
func TestRulePackWatchCoversHiddenAndSymlinkedData(t *testing.T) {
	resetRulePacks(t)
	dir := t.TempDir()
	writeSelfRuleLauncher(t, dir, rulesExe)
	writeRulePackage(t, dir, "rules-watch", rulesExe, "USCC")
	hidden := filepath.Join(dir, ".rules")
	store := filepath.Join(dir, "store")
	if err := os.MkdirAll(hidden, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(store, 0o755); err != nil {
		t.Fatal(err)
	}
	hiddenData := filepath.Join(hidden, "table.json")
	storeData := filepath.Join(store, "table.json")
	if err := os.WriteFile(hiddenData, []byte(`["one"]`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(storeData, []byte(`["one"]`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("store", filepath.Join(dir, "shared")); err != nil {
		t.Skipf("symlink not available: %v", err)
	}
	writeRulePlugins(t, plugin.Entry{Spec: dir})
	first := findRulePack(t, "plugin:rules-watch")
	if first.Err() != nil {
		t.Fatalf("first pack: %v", first.Err())
	}
	oldModel := first.model

	if err := os.WriteFile(hiddenData, []byte(`["two"]`), 0o644); err != nil {
		t.Fatal(err)
	}
	expireRuleWatch()
	second := findRulePack(t, "plugin:rules-watch")
	if second.Generation() == first.Generation() || second.model == first.model {
		t.Fatalf("hidden rule data did not rebuild the pack: %q", second.Generation())
	}
	if !oldModel.retired.Load() {
		t.Fatal("the old detector stayed active after its hidden rule data changed")
	}

	if err := os.WriteFile(storeData, []byte(`["three"]`), 0o644); err != nil {
		t.Fatal(err)
	}
	expireRuleWatch()
	third := findRulePack(t, "plugin:rules-watch")
	if third.Generation() == second.Generation() || third.model == second.model {
		t.Fatalf("symlinked rule data did not rebuild the pack: %q", third.Generation())
	}
}

// Any symlink in the rule pack's tree that leaves the plugin is rejected:
// digesting or executing part of an external folder would make the build
// depend on files the plugin does not own.
func TestRulePackDataSymlinkOutsideFailsClosed(t *testing.T) {
	resetRulePacks(t)
	dir := t.TempDir()
	outside := t.TempDir()
	writeSelfRuleLauncher(t, dir, rulesExe)
	writeRulePackage(t, dir, "rules-data-escape", rulesExe, "USCC")
	if err := os.WriteFile(filepath.Join(outside, "rules.json"), []byte(`["outside"]`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "data")); err != nil {
		t.Skipf("symlink not available: %v", err)
	}
	writeRulePlugins(t, plugin.Entry{Spec: dir})
	p := findRulePack(t, "plugin:rules-data-escape")
	if p.Err() == nil || !p.Covers(nil) {
		t.Fatalf("escaping data symlink: err %v, covers %v", p.Err(), p.Covers(nil))
	}
	if _, err := p.Model().Find(context.Background(), []string{"hi Alice"}); err == nil {
		t.Fatal("an escaping data symlink did not fail closed")
	}
}

// When plugins.json can't be read, masking must fail closed and launchers
// already running must be stopped instead of continuing behind a sentinel.
func TestRulePackUnreadableListFailsClosedAndStopsLauncher(t *testing.T) {
	resetRulePacks(t)
	dir := t.TempDir()
	writeSelfRuleLauncher(t, dir, rulesExe)
	writeRulePackage(t, dir, "rules-unreadable-list", rulesExe, "USCC")
	t.Setenv(fakeVar, "rules")
	t.Setenv(fakeLabel, "USCC")
	writeRulePlugins(t, plugin.Entry{Spec: dir})
	p := findRulePack(t, "plugin:rules-unreadable-list")
	if _, err := p.Model().Find(context.Background(), []string{"hi Alice"}); err != nil {
		t.Fatal(err)
	}
	old := p.model
	before := plugin.ListStamp()
	for plugin.ListStamp() == before {
		if err := os.WriteFile(plugin.ListPath(), []byte("{"), 0o600); err != nil {
			t.Fatal(err)
		}
		if plugin.ListStamp() == before {
			time.Sleep(10 * time.Millisecond)
		}
	}
	packs := RulePacks()
	if len(packs) != 1 || packs[0].Err() == nil || !packs[0].Covers(nil) {
		t.Fatalf("unreadable list returned %+v", packs)
	}
	if !old.retired.Load() {
		t.Fatal("the running launcher was not retired when plugins.json became unreadable")
	}
	old.runner.mu.Lock()
	running := old.runner.h != nil
	old.runner.mu.Unlock()
	if running {
		t.Fatal("the running launcher survived an unreadable plugins.json")
	}
}

// A helper that exits after answering is not reused: the next request
// starts a fresh one instead of failing and entering the failure backoff.
func TestHelperRunnerDoesNotReuseExitedHelper(t *testing.T) {
	resetRulePacks(t)
	dir := t.TempDir()
	writeSelfRuleLauncher(t, dir, rulesExe)
	writeRulePackage(t, dir, "rules-once", rulesExe, "USCC")
	logPath := filepath.Join(t.TempDir(), "log")
	t.Setenv(fakeVar, "rulesonce")
	t.Setenv(fakeLabel, "USCC")
	t.Setenv(fakeLog, logPath)
	writeRulePlugins(t, plugin.Entry{Spec: dir})
	p := findRulePack(t, "plugin:rules-once")
	if _, err := p.Model().Find(context.Background(), []string{"hi Alice"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the one-shot helper exiting", func() bool {
		p.model.runner.mu.Lock()
		h := p.model.runner.h
		p.model.runner.mu.Unlock()
		if h == nil {
			return true
		}
		select {
		case <-h.exited:
			return true
		default:
			return false
		}
	})
	if _, err := p.Model().Find(context.Background(), []string{"second Alice"}); err != nil {
		t.Fatalf("the exited helper was reused: %v", err)
	}
	if starts := countLines(t, logPath, "start "); starts != 2 {
		t.Fatalf("started %d times, want a fresh helper after the exit", starts)
	}
}

// The process can still be alive for a moment after writing its answer.
// Reusing it in that window gets a transport error; the runner then
// replaces it once within the same request instead of entering backoff.
func TestHelperRunnerRetriesHelperExitingBetweenRequests(t *testing.T) {
	resetRulePacks(t)
	dir := t.TempDir()
	writeSelfRuleLauncher(t, dir, rulesExe)
	writeRulePackage(t, dir, "rules-once-wait", rulesExe, "USCC")
	logPath := filepath.Join(t.TempDir(), "log")
	t.Setenv(fakeVar, "rulesoncewait")
	t.Setenv(fakeLabel, "USCC")
	t.Setenv(fakeLog, logPath)
	writeRulePlugins(t, plugin.Entry{Spec: dir})
	p := findRulePack(t, "plugin:rules-once-wait")
	if _, err := p.Model().Find(context.Background(), []string{"hi Alice"}); err != nil {
		t.Fatal(err)
	}
	p.model.runner.mu.Lock()
	h := p.model.runner.h
	p.model.runner.mu.Unlock()
	if h == nil {
		t.Fatal("the one-shot helper was not running")
	}
	select {
	case <-h.exited:
		t.Fatal("the helper exited before the race window could be exercised")
	default:
	}
	if _, err := p.Model().Find(context.Background(), []string{"second Alice"}); err != nil {
		t.Fatalf("the exiting helper was not replaced: %v", err)
	}
	if starts := countLines(t, logPath, "start "); starts != 2 {
		t.Fatalf("started %d times, want 2", starts)
	}
	p.model.runner.mu.Lock()
	lastErr, retryAt := p.model.runner.lastErr, p.model.runner.retryAt
	p.model.runner.mu.Unlock()
	if lastErr != nil || !retryAt.IsZero() {
		t.Fatalf("a one-shot exit entered failure backoff: %v, retry %v", lastErr, retryAt)
	}
}

// stop waits for a helper the idle timer already detached and is still
// ending. A helper that ignores stdin EOF is force-killed instead of
// surviving stop for its five-second grace period.
func TestHelperRunnerStopKillsIdleDetachedHelper(t *testing.T) {
	resetRulePacks(t)
	wasIdle := idleAfter
	idleAfter = 30 * time.Millisecond
	t.Cleanup(func() { idleAfter = wasIdle })

	dir := t.TempDir()
	writeSelfRuleLauncher(t, dir, rulesExe)
	writeRulePackage(t, dir, "rules-stubborn", rulesExe, "USCC")
	t.Setenv(fakeVar, "rulesstubborn")
	t.Setenv(fakeLabel, "USCC")
	writeRulePlugins(t, plugin.Entry{Spec: dir})
	p := findRulePack(t, "plugin:rules-stubborn")
	if _, err := p.Model().Find(context.Background(), []string{"hi Alice"}); err != nil {
		t.Fatal(err)
	}
	r := &p.model.runner
	var h *helper
	waitFor(t, "the idle timer detaching the helper", func() bool {
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.h == nil {
			for eh := range r.ends {
				h = eh
				return true
			}
		}
		return false
	})
	started := time.Now()
	r.stop()
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Fatalf("stop waited %s for a helper it could force-kill", elapsed)
	}
	select {
	case <-h.exited:
	default:
		t.Fatal("stop returned while the detached helper was still running")
	}
}

func TestProtocolOutputBounds(t *testing.T) {
	if _, err := readLineLimited(bufio.NewReader(strings.NewReader(strings.Repeat("x", maxHelloLine+1)+"\n")), maxHelloLine); !errors.Is(err, errProtocolLineTooLong) {
		t.Fatalf("oversize greeting error = %v", err)
	}
	if s, err := readLineLimited(bufio.NewReader(strings.NewReader("{\"device\":\"CPU\"}\n")), maxHelloLine); err != nil || !strings.Contains(s, "CPU") {
		t.Fatalf("valid greeting = %q, %v", s, err)
	}
	var b [4]byte
	binary.LittleEndian.PutUint32(b[:], ^uint32(0))
	r := &reader{r: bufio.NewReader(bytes.NewReader(b[:]))}
	if got := r.string32(maxProtocolMessage); got != "" || r.err == nil || !r.protocol || !strings.Contains(r.err.Error(), "exceeds") {
		t.Fatalf("oversize protocol string: got %q, err %v, protocol %v", got, r.err, r.protocol)
	}
	if helperCallTransport(r.err) {
		t.Fatal("an oversized protocol field was classified as a transport error")
	}
}

// stop waits for an in-flight start to let go, even though it closes the
// request's run first: no helper can start after stop returns.
func TestHelperRunnerStopWaitsForLoad(t *testing.T) {
	r := &helperRunner{turn: make(chan struct{}, 1)}
	run := r.currentRun()
	started := make(chan struct{})
	var ended atomic.Bool
	loadDone := make(chan error, 1)
	go func() {
		_, err := r.load(run, func(stop <-chan struct{}) (*helper, error) {
			close(started)
			<-stop
			time.Sleep(50 * time.Millisecond)
			ended.Store(true)
			return nil, errStopped
		})
		loadDone <- err
	}()
	<-started
	r.stop()
	if !ended.Load() {
		t.Fatal("stop returned while a load was still starting")
	}
	if err := <-loadDone; err != errStopped {
		t.Fatalf("the in-flight load: %v, want errStopped", err)
	}
	if _, err := r.load(run, func(<-chan struct{}) (*helper, error) {
		t.Fatal("start called on a stopped runner")
		return nil, nil
	}); err != errStopped {
		t.Fatalf("load after stop: %v, want errStopped", err)
	}
}

// Two full rule requests with the same new text both complete: the second
// waits for the first to read it, instead of getting afterSent's early
// partial answer.
func TestFullFindDoesNotReturnBacklogEarly(t *testing.T) {
	r := newReader(t, 0)
	entered := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	r.during = func(int) {
		once.Do(func() {
			close(entered)
			<-release
		})
	}
	ctx, cancel := context.WithTimeout(Full(context.Background()), 2*time.Second)
	defer cancel()
	type result struct {
		got [][]redact.Found
		err error
	}
	results := make(chan result, 2)
	ask := func() {
		got, err := r.find(ctx, []string{"hi Alice"})
		results <- result{got, err}
	}
	go ask()
	<-entered
	go ask()
	select {
	case res := <-results:
		t.Fatalf("a concurrent full request returned early: %v, %v", res.got, res.err)
	case <-time.After(50 * time.Millisecond):
	}
	close(release)
	for range 2 {
		res := <-results
		if res.err != nil || len(res.got) != 1 || len(res.got[0]) != 1 {
			t.Fatalf("full request result: %v, %v", res.got, res.err)
		}
	}
}

// Crossing ruleStampSettle between before and after snapshots inside a single
// refreshRulePacks attempt must not look like a concurrent file edit (#10941),
// while a real write between before and after still triggers a retry.
func TestRulePackRefreshSurvivesSettleBoundary(t *testing.T) {
	resetRulePacks(t)
	dir := t.TempDir()
	writeSelfRuleLauncher(t, dir, rulesExe)
	writeRulePackage(t, dir, "rules-settle", rulesExe, "USCC")
	dataFile := filepath.Join(dir, "table.json")
	if err := os.WriteFile(dataFile, []byte(`["one"]`), 0o644); err != nil {
		t.Fatal(err)
	}
	writeRulePlugins(t, plugin.Entry{Spec: dir})

	base := time.Now()
	var clockMu sync.Mutex
	curNow := base
	oldNow, oldAfter := ruleNow, afterRulePackBuild
	t.Cleanup(func() {
		ruleNow = oldNow
		afterRulePackBuild = oldAfter
	})
	ruleNow = func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return curNow
	}

	// 1) Clock crosses ruleStampSettle mid-build with no file edits: must
	// succeed on the very first attempt without false errRuleChanged.
	builds := 0
	afterRulePackBuild = func() {
		builds++
		clockMu.Lock()
		curNow = base.Add(2 * ruleStampSettle)
		clockMu.Unlock()
	}
	p := findRulePack(t, "plugin:rules-settle")
	if p.Err() != nil {
		t.Fatalf("pack failed across settle boundary: %v", p.Err())
	}
	if builds != 1 {
		t.Fatalf("builds = %d across settle boundary with no edits, want 1", builds)
	}

	// 2) Real file edit mid-build must still be detected and retried cleanly.
	clockMu.Lock()
	curNow = time.Now().Add(2 * ruleStampSettle)
	clockMu.Unlock()
	expireRuleWatch()
	if err := os.WriteFile(dataFile, []byte(`["two"]`), 0o644); err != nil {
		t.Fatal(err)
	}
	builds = 0
	afterRulePackBuild = func() {
		builds++
		if builds == 1 {
			_ = os.WriteFile(dataFile, []byte(`["three"]`), 0o644)
		}
	}
	p2 := findRulePack(t, "plugin:rules-settle")
	if p2.Err() != nil {
		t.Fatalf("pack failed after real mid-build edit: %v", p2.Err())
	}
	if builds != 2 {
		t.Fatalf("builds = %d after real mid-build edit, want 2", builds)
	}
	if p2.Generation() == p.Generation() {
		t.Fatalf("pack did not rebuild after edit: %q", p2.Generation())
	}
}
