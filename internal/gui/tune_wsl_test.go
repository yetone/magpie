package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/tune"
)

// Nine499 on #7460: Claude Code run in a WSL distro, magpie on Windows.
// Usage › Context's Use on its window wrote
// {"modelSettings":{"claude-opus-5":{"autoCompactWindow":150000}}} into
// Windows' C:\Users\…\.claude\settings.json, and the card said the cache
// was kept 5 minutes while the distro's file said 1h. The distro's
// Claude Code has a card of its own, read from the distro's settings.json,
// and Use and Undo on it change that file, never this computer's.
func TestTuneCardIsTheWSLClaudes(t *testing.T) {
	host := sandboxHome(t)
	for _, k := range []string{"CLAUDE_CODE_AUTO_COMPACT_WINDOW", "FORCE_PROMPT_CACHING_5M", "CLAUDE_CODE_PROMPT_CACHE_TTL", "CLAUDE_CODE_SUBAGENT_PROMPT_CACHE_TTL"} {
		t.Setenv(k, "")
	}
	tuneForget()
	t.Cleanup(tuneForget)
	root := t.TempDir()
	const probe = "home:/home/me\ndir:.claude\nbin:claude\n"
	t.Cleanup(agent.FakeWSL(map[string]string{"Ubuntu": probe}, map[string]string{"Ubuntu": root}))
	path := filepath.Join(root, "home", "me", ".claude", "settings.json")
	own := filepath.Join(host, ".claude", "settings.json")
	const ownBody = `{"theme":"light"}`
	for p, body := range map[string]string{path: `{"theme":"dark","promptCacheTtl":"1h"}`, own: ownBody} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// magpie lists its agents, the distros' with them, as it starts
	agent.All()
	const id = "claude@wsl:Ubuntu"
	by := map[string][]tune.Call{id: tune.FromCalls(tuneCalls("claude", "claude-opus-5", 80))}
	card := func() tuneAgent {
		t.Helper()
		st := adviseOf(by, 7, "")
		for _, a := range st.Agents {
			if a.Agent == id {
				if a.Calls != 160 {
					t.Fatalf("the distro's card %+v", a)
				}
				return a
			}
			if a.Calls != 0 {
				t.Fatalf("the distro's calls on this computer's card: %+v", a)
			}
		}
		t.Fatalf("no card for the distro's Claude Code in %+v", st)
		return tuneAgent{}
	}
	advice := func(a tuneAgent, knob string) tuneAdvice {
		t.Helper()
		for _, ad := range a.Advice {
			if ad.Knob == knob {
				return ad
			}
		}
		t.Fatalf("no %s on %+v", knob, a)
		return tuneAdvice{}
	}
	if s := advice(card(), agent.TuneCache).Setting; s.Value != "1h" {
		t.Fatalf("the distro's card has the cache at %+v; its file says 1h", s)
	}
	if ad := advice(card(), agent.TuneCompact); ad.Model != "claude-opus-5" || ad.Compact == nil {
		t.Fatalf("window advice %+v", ad)
	}

	mux := http.NewServeMux()
	tuneRoutes(mux)
	post := func(route, body string, want int) agent.TuneSetting {
		t.Helper()
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("POST", "/api/tune/"+route, strings.NewReader(body)))
		if rec.Code != want {
			t.Fatalf("%s %s returned %d: %.250s", route, body, rec.Code, rec.Body)
		}
		var s agent.TuneSetting
		json.Unmarshal(rec.Body.Bytes(), &s)
		return s
	}
	s := post("apply", `{"agent":"claude@wsl:Ubuntu","knob":"compact","model":"claude-opus-5","value":"150000"}`, 200)
	if s.Value != "150000" || !s.Ours {
		t.Fatalf("apply answered %+v", s)
	}
	if v, _ := edit.GetJSON(path, "modelSettings.claude-opus-5.autoCompactWindow"); v != "150000" {
		t.Fatalf("the distro's settings.json:\n%s", must(os.ReadFile(path)))
	}
	if got := string(must(os.ReadFile(own))); got != ownBody {
		t.Fatalf("this computer's settings.json was written:\n%s", got)
	}
	if ad := advice(card(), agent.TuneCompact); ad.Setting.Value != "150000" || !ad.Setting.Ours {
		t.Fatalf("the card after Use %+v", ad.Setting)
	}
	post("undo", `{"agent":"claude","knob":"compact","model":"claude-opus-5"}`, 400)
	post("undo", `{"agent":"claude@wsl:Ubuntu","knob":"compact","model":"claude-opus-5"}`, 200)
	if got := string(must(os.ReadFile(path))); strings.Contains(got, "modelSettings") || !strings.Contains(got, `"dark"`) {
		t.Fatalf("the distro's settings.json after Undo:\n%s", got)
	}
	post("apply", `{"agent":"claude@wsl:Missing","knob":"compact","model":"claude-opus-5","value":"150000"}`, 400)
	if got := string(must(os.ReadFile(own))); got != ownBody {
		t.Fatalf("this computer's settings.json was written:\n%s", got)
	}
}

// Nine499 again, on #8171: the Context page still said 5 minutes for a
// Claude Code run in WSL only. Windows' .claude, a folder with nothing of
// Claude Code's in it, is no card beside the distro's: its default cache
// isn't told. A cache set on Windows, or a window magpie put there, is.
func TestTuneNoWindowsCardForWSLOnly(t *testing.T) {
	host := sandboxHome(t)
	for _, k := range []string{"CLAUDE_CODE_AUTO_COMPACT_WINDOW", "FORCE_PROMPT_CACHING_5M", "CLAUDE_CODE_PROMPT_CACHE_TTL", "CLAUDE_CODE_SUBAGENT_PROMPT_CACHE_TTL"} {
		t.Setenv(k, "")
	}
	tuneForget()
	t.Cleanup(tuneForget)
	root := t.TempDir()
	t.Cleanup(agent.FakeWSL(map[string]string{"Ubuntu": "home:/home/me\ndir:.claude\nbin:claude\n"}, map[string]string{"Ubuntu": root}))
	path := filepath.Join(root, "home", "me", ".claude", "settings.json")
	own := filepath.Join(host, ".claude", "settings.json")
	for p, body := range map[string]string{path: `{"promptCacheTtl":"1h"}`, own: `{}`} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	agent.All()
	const id = "claude@wsl:Ubuntu"
	by := map[string][]tune.Call{id: tune.FromCalls(tuneCalls("claude", "claude-opus-5", 80))}
	hostCard := func() *tuneAgent {
		t.Helper()
		var mine *tuneAgent
		wsl := false
		for _, a := range adviseOf(by, 7, "").Agents {
			switch {
			case a.Agent == id:
				wsl = true
			case a.Agent == "claude":
				mine = &a
			}
		}
		if !wsl {
			t.Fatal("no card for the distro's Claude Code")
		}
		return mine
	}
	if a := hostCard(); a != nil {
		t.Fatalf("Windows' Claude Code, with no calls and nothing set, has a card beside the distro's: %+v", *a)
	}
	// a window the old card put into Windows' file keeps its Undo there
	if err := agent.TuneApply("", "claude", agent.TuneCompact, "claude-opus-5", "150000"); err != nil {
		t.Fatal(err)
	}
	tuneForget()
	a := hostCard()
	if a == nil || len(a.Advice) != 1 || a.Advice[0].Knob != agent.TuneCompact || !a.Advice[0].Setting.Ours {
		t.Fatalf("magpie's window in Windows' file, its Undo: %+v", a)
	}
	if err := agent.TuneUndo("", "claude", agent.TuneCompact, "claude-opus-5"); err != nil {
		t.Fatal(err)
	}
	// Windows' own cache, set there, is told
	if err := os.WriteFile(own, []byte(`{"promptCacheTtl":"1h"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	tuneForget()
	if a := hostCard(); a == nil || len(a.Advice) != 1 || a.Advice[0].Setting.Value != "1h" {
		t.Fatalf("a cache set on Windows: %+v", a)
	}
}

// A WSL distro's Claude Code files are advised under its own id, apart
// from this computer's.
func TestTuneCallsKeyedByDistro(t *testing.T) {
	for _, c := range []struct{ agent, wsl, want string }{
		{"claude", "", "claude"},
		{"claude", "Ubuntu", "claude@wsl:Ubuntu"},
		{"codex", "", "codex"},
	} {
		if got := tuneCallsKey(c.agent, c.wsl); got != c.want {
			t.Errorf("tuneCallsKey(%q, %q) = %q, want %q", c.agent, c.wsl, got, c.want)
		}
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}
