package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/settings"
)

// Nine499 on #7460: Claude Code run in WSL, and the Context tab's Use on
// its window wrote modelSettings into Windows' C:\Users\…\.claude
// settings.json; the card's prompt cache said 5 minutes while the
// distro's file said 1h. A distro's Claude Code is read and changed in
// the distro's settings.json, its Undo and what Sync wrote from Long
// conversations stashed under its own id, never this computer's.
func TestTuneWSLClaudeIsTheDistros(t *testing.T) {
	root, home := claudeDistroHome(t, `{"theme":"dark","promptCacheTtl":"1h"}`)
	for _, k := range []string{claudeCompactEnv, "FORCE_PROMPT_CACHING_5M", "CLAUDE_CODE_PROMPT_CACHE_TTL", "CLAUDE_CODE_SUBAGENT_PROMPT_CACHE_TTL"} {
		t.Setenv(k, "")
	}
	const ownBody = `{"theme":"light"}`
	own := filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), "settings.json")
	writeFile(t, own, ownBody)
	_, opened := fakeWSL(t, "Ubuntu\r\n", "Ubuntu\r\n", map[string]string{"Ubuntu": "home:/home/me\ndir:.claude\n"}, map[string]string{"Ubuntu": root})
	wslDistros()
	ws := TuneWSLClaudes()
	if len(ws) != 1 || ws[0].ID != "claude@wsl:Ubuntu" || ws[0].Settings == nil {
		t.Fatalf("WSL Claude Codes %+v (opened %v)", ws, *opened)
	}
	c := ws[0].Settings
	path := filepath.Join(home, ".claude", "settings.json")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}

	if s, err := c.TuneRead(TuneCache, ""); err != nil || s.Value != "1h" || s.Source != "settings" {
		t.Fatalf("the distro's cache read %+v %v; want its 1h", s, err)
	}
	if s, _ := TuneRead("", "claude", TuneCache, ""); s.Value != "" {
		t.Fatalf("this computer's cache read %+v; its file sets none", s)
	}
	if got := c.TuneCacheHere(); len(got) != 1 || got[0].Knob != TuneCache || got[0].Setting.Value != "1h" {
		t.Fatalf("the distro's cache rows %+v", got)
	}

	// Use on a model's window: the distro's file, Undo kept under its id
	must(c.TuneApply(TuneCompact, "claude-opus-5", "150000"))
	if v, _ := edit.GetJSON(path, "modelSettings.claude-opus-5.autoCompactWindow"); v != "150000" {
		t.Fatalf("the distro's settings.json:\n%s", readFile(path))
	}
	if got := readFile(own); got != ownBody {
		t.Fatalf("this computer's settings.json was written:\n%s", got)
	}
	if s, _ := c.TuneRead(TuneCompact, "claude-opus-5"); s.Value != "150000" || s.Source != "model" || !s.Ours {
		t.Fatalf("read after Use %+v", s)
	}
	if kept := c.TuneKept(); len(kept) != 1 || kept[0].Model != "claude-opus-5" || kept[0].Knob != TuneCompact {
		t.Fatalf("the distro's card keeps %+v", kept)
	}
	if kept := TuneKept("", "claude"); len(kept) != 0 {
		t.Fatalf("this computer's card keeps the distro's Use: %+v", kept)
	}
	if err := TuneUndo("", "claude", TuneCompact, "claude-opus-5"); err == nil {
		t.Fatal("this computer's card undid the distro's Use")
	}
	must(c.TuneUndo(TuneCompact, "claude-opus-5"))
	if v, ok := edit.GetJSON(path, "modelSettings"); ok {
		t.Fatalf("modelSettings left after Undo: %s", v)
	}
	if v, _ := edit.GetJSON(path, "theme"); v != "dark" {
		t.Fatalf("Undo lost the distro's own settings:\n%s", readFile(path))
	}

	// the distro's cache picked on the card
	must(c.TuneApply(TuneCache, "", "5m"))
	if v, _ := edit.GetJSON(path, "promptCacheTtl"); v != "5m" {
		t.Fatalf("cache not in the distro's file:\n%s", readFile(path))
	}
	must(c.TuneUndo(TuneCache, ""))
	if v, _ := edit.GetJSON(path, "promptCacheTtl"); v != "1h" {
		t.Fatalf("Undo of the cache:\n%s", readFile(path))
	}

	// a window this computer's Sync wrote from Long conversations is
	// this computer's: in the distro's file the same value is the user's
	tuneWrite(t, path, `{"env":{"`+claudeCompactEnv+`":"272000"}}`)
	stash(map[string]string{"claude.compact_window": "272000", "claude.compact_long": "1"})
	if s, _ := c.TuneRead(TuneCompact, "claude-opus-5"); s.Source == TuneLong || s.Locked != claudeCompactEnv {
		t.Fatalf("read through this computer's stash %+v", s)
	}
	// the one Sync wrote into the distro is Long conversations', and Use
	// sets that, not the model's own window
	forget("claude.compact_window", "claude.compact_long")
	stash(map[string]string{"claude@wsl:Ubuntu.compact_window": "272000", "claude@wsl:Ubuntu.compact_long": "1"})
	if s, _ := c.TuneRead(TuneCompact, "claude-opus-5"); s.Source != TuneLong || s.Locked != "" {
		t.Fatalf("Long conversations in the distro read %+v", s)
	}
	if s, _ := TuneRead("", "claude", TuneCompact, "claude-opus-5"); s.Source == TuneLong {
		t.Fatalf("this computer's card reads the distro's Long conversations: %+v", s)
	}
	must(c.TuneApply(TuneCompact, "claude-opus-5", "400000"))
	if got := settings.Load(); got.CompactAt != 400000 {
		t.Fatalf("Long conversations %d, want 400000", got.CompactAt)
	}
	if _, ok := edit.GetJSON(path, "modelSettings"); ok {
		t.Fatalf("a model's own window beside Long conversations:\n%s", readFile(path))
	}
	if got := readFile(own); got != ownBody {
		t.Fatalf("this computer's settings.json was written:\n%s", got)
	}
}

// A stopped distro's Claude Code has no card: its files aren't opened,
// which would start it.
func TestTuneWSLClaudeStoppedUnread(t *testing.T) {
	root, _ := claudeDistroHome(t, `{"promptCacheTtl":"1h"}`)
	b, _ := json.Marshal(map[string]*distro{
		"Stopped": {Name: "Stopped", Home: "/home/me", Root: root, Has: map[string]bool{"dir:.claude": true}},
	})
	os.MkdirAll(filepath.Dir(wslStatePath()), 0o755)
	os.WriteFile(wslStatePath(), b, 0o600)
	asked, opened := fakeWSL(t, "Stopped\r\n", "", nil, nil)
	if ds := wslDistros(); len(ds) != 1 || ds[0].Running {
		t.Fatalf("distros %+v", ds)
	}
	if ws := TuneWSLClaudes(); len(ws) != 0 {
		t.Fatalf("a stopped distro's Claude Code read: %+v", ws)
	}
	if len(*asked) != 0 || len(*opened) != 0 {
		t.Fatalf("asked %v opened %v", *asked, *opened)
	}
}
