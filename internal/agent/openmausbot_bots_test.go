package agent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// ombHeld says whether OpenMausBot runs, for its bots' files, for the
// rest of the test.
func ombHeld(t *testing.T, yes bool) {
	t.Helper()
	was := ombBotsHeld
	ombBotsHeld = func() bool { return yes }
	t.Cleanup(func() { ombBotsHeld = was; ombPendingSeen.forget() })
	ombPendingSeen.forget()
}

// ombBotsCase is the reporter's OpenMausBot (a user on X, 0.1.5136): bots
// picked on magpie's engine while it was a Claude endpoint, with an
// effort and a 1M model's [1m], beside a bot on the user's own Codex
// engine. Written as OpenMausBot writes bots.json (bots-text.ts: each
// bot JSON.stringify'd, joined in one array) and routines.json.
type ombBotsCase struct {
	bots, routines, config string
	gemini                 string // the [1m] model the Claude endpoint listed
}

func ombBotsWritten(t *testing.T, dir, gemini string) ombBotsCase {
	t.Helper()
	c := ombBotsCase{gemini: gemini}
	c.bots = `[{"id":"b1","name":"Maus","modelSelection":{"instanceId":"magpie","model":"` + gemini + `","effort":"high"},` +
		`"fallback":[{"instanceId":"magpie","model":"relay/gpt-5.5","effort":"max"},{"instanceId":"codex","model":"gpt-5.5","effort":"high"}],` +
		`"tasks":[{"threadId":"t1","title":"Untitled","modelSelection":{"instanceId":"magpie","model":"relay/glm-4.6","effort":"ultra"},"resumeCursors":{}},{"threadId":"t2","title":"<b>&</b>","resumeCursors":{}}],"resumeCursors":{}},` +
		`{"id":"b2","name":"Coder","modelSelection":{"instanceId":"codex","model":"gpt-5.5","effort":"high"},"resumeCursors":{}}]`
	c.routines = `{"routines":[{"id":"r1","name":"Daily","modelSelection":{"instanceId":"magpie","model":"` + gemini + `","effort":"low"}},{"id":"r2","modelSelection":{"instanceId":"claude","model":"claude-sonnet-5[1m]","effort":"high"}}]}`
	writeFile(t, filepath.Join(dir, "bots.json"), c.bots)
	writeFile(t, filepath.Join(dir, "routines.json"), c.routines)
	os.Chmod(filepath.Join(dir, "bots.json"), 0o600) // as OpenMausBot writes it (atomic.ts)
	return c
}

// ombChoiceAt decodes the model choice at keys in the JSON file at path,
// strictly as OpenMausBot's ModelSelection.
func ombChoiceAt(t *testing.T, raw string, keys ...any) map[string]any {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		t.Fatalf("%v\n%s", err, raw)
	}
	for _, k := range keys {
		switch k := k.(type) {
		case string:
			v = v.(map[string]any)[k]
		case int:
			v = v.([]any)[k]
		}
	}
	m, _ := v.(map[string]any)
	return m
}

// The reporter's case: magpie's engine became OpenMausBot's
// OpenAI-compatible one, which offers no effort and lists models without
// Claude Code's [1m], while every bot on it still saved an effort and a
// [1m] model, so each turn failed with `effort "high" is not offered`.
// The bots on magpie's engine are moved over: effort to the variant of
// the same name, the model to the id the engine lists. The user's bot on
// Codex, and everything else, is left byte for byte.
func TestOpenMausBotBotsMoveToTheAPIEngine(t *testing.T) {
	t.Cleanup(provider.AntigravityBuiltinForTest()) // the retired built-in route
	home := syncHome(t)
	stashHome(t)
	ombRelay(t)
	ombAntigravity(t)
	ombHasClaude(t, true)
	ombHeld(t, false)
	dir := filepath.Join(home, ".openmausbot")
	path := filepath.Join(dir, "config.json")
	t.Setenv("OMB_DATA_DIR", dir) // the round reads $HOME, stashHome's now
	writeFile(t, path, `{"instances":{"codex":{"driver":"codex"}}}`)
	a := openMausBot(home)
	if err := a.Field("provider").Set(magpieID); err != nil {
		t.Fatal(err)
	}
	const gemini = "antigravity/gemini-3.8-flash[1m]"
	if !slices.Contains(ombSaved(path), gemini) {
		t.Fatalf("the Claude endpoint didn't list %s: %q", gemini, ombSaved(path))
	}
	c := ombBotsWritten(t, dir, gemini)
	if err := ombListedOnce(); err != nil {
		t.Fatal(err)
	}
	if got := readFile(filepath.Join(dir, "bots.json")); got != c.bots {
		t.Fatalf("bots on the Claude endpoint changed:\n%s", got)
	}

	ombHasClaude(t, false) // the claude CLI went: the engine is OpenAI-compatible now
	if err := ombListedOnce(); err != nil {
		t.Fatal(err)
	}
	if ombDriver(path) != ombAPIDriver {
		t.Fatalf("not on the OpenAI-compatible engine: %s", readFile(path))
	}
	api := ombSaved(path)
	bots := readFile(filepath.Join(dir, "bots.json"))
	for _, at := range [][]any{{0, "modelSelection"}, {0, "fallback", 0}, {0, "tasks", 0, "modelSelection"}} {
		sel := ombChoiceAt(t, bots, at...)
		if _, ok := sel["effort"]; ok {
			t.Errorf("%v still has an effort: %v", at, sel)
		}
		if m, _ := sel["model"].(string); !slices.Contains(api, m) {
			t.Errorf("%v: model %q not one the engine lists (%q)", at, m, api)
		}
	}
	if sel := ombChoiceAt(t, bots, 0, "modelSelection"); sel["variant"] != "high" || sel["model"] != "antigravity/gemini-3.8-flash" {
		t.Errorf("the reporter's bot: %v", sel)
	}
	if sel := ombChoiceAt(t, bots, 0, "fallback", 0); sel["variant"] != "max" || sel["model"] != "relay/gpt-5.5" {
		t.Errorf("its backup: %v", sel)
	}
	// ultra is no variant this engine offers: the model's own default
	if sel := ombChoiceAt(t, bots, 0, "tasks", 0, "modelSelection"); len(sel) != 2 || sel["model"] != "relay/glm-4.6" {
		t.Errorf("a thread's own model: %v", sel)
	}
	want := strings.NewReplacer(
		`"model":"`+gemini+`","effort":"high"`, `"model":"antigravity/gemini-3.8-flash","variant":"high"`,
		`"model":"relay/gpt-5.5","effort":"max"`, `"model":"relay/gpt-5.5","variant":"max"`,
		`"model":"relay/glm-4.6","effort":"ultra"`, `"model":"relay/glm-4.6"`,
	).Replace(c.bots)
	if bots != want {
		t.Errorf("more changed than magpie's choices (the Codex bot and backup, the rest of each bot):\n got %s\nwant %s", bots, want)
	}
	routines := readFile(filepath.Join(dir, "routines.json"))
	if want := strings.Replace(c.routines, `"model":"`+gemini+`","effort":"low"`, `"model":"antigravity/gemini-3.8-flash","variant":"low"`, 1); routines != want {
		t.Errorf("routines:\n got %s\nwant %s", routines, want)
	}
	// NTFS has no Unix permission bits and reports writable files as 0666
	st, err := os.Stat(filepath.Join(dir, "bots.json"))
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 {
		t.Errorf("bots.json's mode not kept: %v", st.Mode())
	}
	if ombBotsPending(path, dir) {
		t.Error("still pending after the move")
	}
	// moved once: a second round writes nothing
	before, _ := os.Stat(filepath.Join(dir, "bots.json"))
	if err := ombListedOnce(); err != nil {
		t.Fatal(err)
	}
	if after, _ := os.Stat(filepath.Join(dir, "bots.json")); !after.ModTime().Equal(before.ModTime()) {
		t.Error("bots.json written again with nothing to move")
	}

	// a claude to run again: the engine is a Claude endpoint, whose driver
	// offers no variant, so the choices are moved back, an effort for each
	// variant and Claude Code's spelling for each model
	ombHasClaude(t, true)
	if err := ombListedOnce(); err != nil {
		t.Fatal(err)
	}
	if ombDriver(path) != "claudeAgent" {
		t.Fatalf("not a Claude endpoint again: %s", readFile(path))
	}
	if got, want := readFile(filepath.Join(dir, "bots.json")), strings.Replace(c.bots, `,"effort":"ultra"`, "", 1); got != want {
		t.Errorf("bots not moved back:\n got %s\nwant %s", got, want)
	}
	if got := readFile(filepath.Join(dir, "routines.json")); got != c.routines {
		t.Errorf("routines not moved back:\n got %s\nwant %s", got, c.routines)
	}
	if ombBotsPending(path, dir) {
		t.Error("still pending after the move back")
	}
}

// OpenMausBot's default for new bots and its recovery backup, in
// config.json, are choices on magpie's engine too.
func TestOpenMausBotDefaultsMoveToTheAPIEngine(t *testing.T) {
	home := syncHome(t)
	stashHome(t)
	ombRelay(t)
	ombHasClaude(t, false)
	ombHeld(t, false)
	dir := filepath.Join(home, ".openmausbot")
	path := filepath.Join(dir, "config.json")
	t.Setenv("OMB_DATA_DIR", dir)
	writeFile(t, path, `{
  "defaultModelSelection": {
    "instanceId": "magpie",
    "model": "relay/gpt-5.5",
    "effort": "xhigh"
  },
  "automaticRecovery": {
    "enabled": true,
    "backup": {
      "instanceId": "codex",
      "model": "gpt-5.5",
      "effort": "high"
    }
  },
  "newBotDefaults": {
    "profile": {
      "modelSelection": {
        "instanceId": "magpie",
        "model": "relay/gpt-5.5",
        "effort": "xhigh"
      }
    }
  },
  "newBots": {
    "effort": "high"
  },
  "instances": {
    "codex": {
      "driver": "codex"
    }
  }
}`)
	if err := openMausBot(home).Field("provider").Set(magpieID); err != nil {
		t.Fatal(err)
	}
	raw := readFile(path)
	for _, at := range [][]any{{"defaultModelSelection"}, {"newBotDefaults", "profile", "modelSelection"}} {
		if sel := ombChoiceAt(t, raw, at...); sel["variant"] != "xhigh" || sel["effort"] != nil || sel["model"] != "relay/gpt-5.5" {
			t.Errorf("%v: %v", at, sel)
		}
	}
	if sel := ombChoiceAt(t, raw, "automaticRecovery", "backup"); sel["effort"] != "high" || sel["variant"] != nil {
		t.Errorf("a backup on the user's Codex changed: %v", sel)
	}
	if v := ombChoiceAt(t, raw, "newBots"); v["effort"] != "high" {
		t.Errorf("the user's effort for new bots changed: %v", v)
	}
}

// A bots.json OpenMausBot was writing, or one that doesn't parse, is
// unknown, not empty: it is left as it is.
func TestOpenMausBotUnreadBotsLeftAlone(t *testing.T) {
	home := syncHome(t)
	stashHome(t)
	ombRelay(t)
	ombHasClaude(t, false)
	ombHeld(t, false)
	dir := filepath.Join(home, ".openmausbot")
	path := filepath.Join(dir, "config.json")
	t.Setenv("OMB_DATA_DIR", dir)
	writeFile(t, path, `{}`)
	half := `[{"id":"b1","modelSelection":{"instanceId":"magpie","model":"relay/gpt-5.5[1m]","effort":"high"}},{"id":"b2","modelSel`
	writeFile(t, filepath.Join(dir, "bots.json"), half)
	writeFile(t, filepath.Join(dir, "routines.json"), `{"routines":{"instanceId":"magpie","effort":"high"}}`)
	if err := openMausBot(home).Field("provider").Set(magpieID); err != nil {
		t.Fatal(err)
	}
	if ombDriver(path) != ombAPIDriver {
		t.Fatal("not on the OpenAI-compatible engine")
	}
	if got := readFile(filepath.Join(dir, "bots.json")); got != half {
		t.Errorf("a half-written bots.json was written over:\n%s", got)
	}
	if got := readFile(filepath.Join(dir, "routines.json")); got != `{"routines":{"instanceId":"magpie","effort":"high"}}` {
		t.Errorf("a routines.json of another shape was written over:\n%s", got)
	}
	if ombBotsPending(path, dir) {
		t.Error("an unread file read as pending")
	}
}

// OpenMausBot holds its bots in memory and writes bots.json from them, so
// nothing is written while it runs: its Agents row offers the Restart,
// which moves them once it has quit and before it opens again.
func TestOpenMausBotBotsMovedOnRestart(t *testing.T) {
	home := restartSandbox(t)
	ombHasClaude(t, false)
	ombRelay(t)
	apps := filepath.Join(home, "Applications")
	bundle := macApp(t, apps, "OpenMausBot.app", "com.openmausbot.app", "OpenMausBot")
	restartOnMac = true
	appFolders = func() []string { return []string{apps} }
	alive, up := true, time.Hour
	exe := filepath.Join(bundle, "Contents", "MacOS", "OpenMausBot")
	running = func(pat string) []runningProc {
		if alive && regexp.MustCompile(pat).MatchString(exe) {
			return []runningProc{{up, exe}}
		}
		return nil
	}
	was := ombBotsHeld
	ombBotsHeld = func() bool { return alive }
	t.Cleanup(func() { ombBotsHeld = was; ombPendingSeen.forget() })
	ombPendingSeen.forget()
	a := openMausBot(home)
	t.Setenv("OMB_DATA_DIR", a.Dir)
	// on the OpenAI-compatible engine since before OpenMausBot started
	alive = false
	writeFile(t, a.Path, `{"instances":{"codex":{"driver":"codex"}}}`)
	if err := a.Field("provider").Set(magpieID); err != nil {
		t.Fatal(err)
	}
	wrote := time.Now().Add(-2 * time.Hour)
	os.Chtimes(a.Path, wrote, wrote)
	alive = true
	if got := a.AppBehind(); got != nil {
		t.Fatalf("behind with nothing to move: %v", got)
	}

	bots := `[{"id":"b1","modelSelection":{"instanceId":"magpie","model":"relay/gpt-5.5","effort":"high"},"resumeCursors":{}}]`
	writeFile(t, filepath.Join(a.Dir, "bots.json"), bots)
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if err := ombListedOnce(); err != nil {
		t.Fatal(err)
	}
	if got := readFile(filepath.Join(a.Dir, "bots.json")); got != bots {
		t.Fatalf("bots.json written while OpenMausBot runs:\n%s", got)
	}
	if a.AppBehind() == nil {
		t.Fatal("no Restart for an OpenMausBot holding bots its engine refuses")
	}

	var did []string
	appQuit = func(_ context.Context, b string) error {
		did = append(did, "quit")
		alive = false
		return nil
	}
	appOpen = func(_ context.Context, b string) error {
		did = append(did, "open:"+readFile(filepath.Join(a.Dir, "bots.json")))
		alive, up = true, 0
		return nil
	}
	if err := a.RestartApp(context.Background()); err != nil {
		t.Fatal(err)
	}
	moved := `[{"id":"b1","modelSelection":{"instanceId":"magpie","model":"relay/gpt-5.5","variant":"high"},"resumeCursors":{}}]`
	if want := []string{"quit", "open:" + moved}; !slices.Equal(did, want) {
		t.Fatalf("did %q, want %q", did, want)
	}
	if a.AppBehind() != nil {
		t.Fatal("still offered after the restart")
	}
}
