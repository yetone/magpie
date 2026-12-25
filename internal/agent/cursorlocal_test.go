package agent

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
	"github.com/yetone/magpie/internal/usage"
)

// Cursor Private Inference (#299) is found by its product.json among the
// apps, beside a regular Cursor of the same app name that isn't it, and its
// row gives the command that starts it on magpie, with its own key; its
// requests are its own in the usage, not Cursor's.
func TestCursorLocal(t *testing.T) {
	root := t.TempDir()
	app := func(dir, nameShort, exe string) {
		t.Helper()
		res := filepath.Join(root, dir, "Contents", "Resources", "app")
		if err := os.MkdirAll(res, 0o755); err != nil {
			t.Fatal(err)
		}
		os.WriteFile(filepath.Join(res, "product.json"), []byte(`{"nameShort":"`+nameShort+`","applicationName":"cursor","dataFolderName":".cursor"}`), 0o644)
		if exe != "" {
			os.WriteFile(filepath.Join(root, dir, "Contents", "Info.plist"), []byte("<plist><dict>\n\t<key>CFBundleExecutable</key>\n\t<string>"+exe+"</string>\n</dict></plist>"), 0o644)
		}
	}
	app("Cursor.app", "Cursor", "Cursor")
	if got := findCursorLocal([]string{root, filepath.Join(root, "none")}); got != "" {
		t.Fatalf("a regular Cursor found as it: %q", got)
	}
	app("Cursor Private Inference.app", "Cursor Private Inference", "Cursor PI")
	want := filepath.Join(root, "Cursor Private Inference.app", "Contents", "MacOS", "Cursor PI")
	if got := findCursorLocal([]string{root}); got != want {
		t.Fatalf("found %q, want %q", got, want)
	}
	os.Remove(filepath.Join(root, "Cursor Private Inference.app", "Contents", "Info.plist"))
	if got := findCursorLocal([]string{root}); filepath.Base(got) != "Cursor" || !strings.Contains(got, "Private Inference.app") {
		t.Fatalf("without an Info.plist: %q", got)
	}

	// the command: the gateway's /v1 and the agent's key, the app quoted
	cmd := CursorLocalLaunch("/Applications/It's.app/Contents/MacOS/Cursor", "http://127.0.0.1:3425")
	for _, s := range []string{"CURSOR_LOCAL_AGENT_BASE_URL", "http://127.0.0.1:3425/v1", "CURSOR_LOCAL_AGENT_API_KEY", gateway.TokenFor("cursor-local")} {
		if !strings.Contains(cmd, s) {
			t.Errorf("%q lacks %q", cmd, s)
		}
	}
	if runtime.GOOS != "windows" && !strings.HasSuffix(cmd, ` '/Applications/It'\''s.app/Contents/MacOS/Cursor'`) {
		t.Errorf("app not quoted: %q", cmd)
	}

	// the agent: there and launchable when the app is, else not there
	old := cursorLocalApp
	t.Cleanup(func() { cursorLocalApp = old })
	a, err := Find(CursorLocalID)
	if err != nil {
		t.Fatal(err)
	}
	cursorLocalApp = func() string { return want }
	if !a.detect() || !strings.Contains(a.Launch(), want) {
		t.Errorf("installed: detect %v, launch %q", a.detect(), a.Launch())
	}
	cursorLocalApp = func() string { return "" }
	if a.detect() || a.Launch() != "" {
		t.Error("not installed, yet there")
	}

	if got := usage.AgentOf("cursor-local"); got != CursorLocalID {
		t.Errorf("AgentOf(cursor-local) = %q", got)
	}
	if got := usage.AgentOf("Cursor/3.2"); got != "cursor" {
		t.Errorf("AgentOf(Cursor/3.2) = %q", got)
	}
}

// Its row connects as other agents' do, with no command to run (mamba on
// Discord): magpie sets CURSOR_LOCAL_AGENT_BASE_URL and _API_KEY for the
// user, which only this build reads, notes it, sets them again when the
// gateway is served (the Mac's launchd forgets them at a restart, and the
// port may change), and clears them on disconnect.
func TestCursorLocalConnects(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	var set []map[string]string
	oldEnv, oldHas, oldApp := cursorLocalUserEnv, cursorLocalUserHas, cursorLocalApp
	t.Cleanup(func() { cursorLocalUserEnv, cursorLocalUserHas, cursorLocalApp = oldEnv, oldHas, oldApp })
	cursorLocalUserEnv = func(env map[string]string) error { set = append(set, env); return nil }
	cursorLocalUserHas = func() (map[string]string, error) { return set[len(set)-1], nil }
	cursorLocalApp = func() string { return "/Applications/Cursor Private Inference.app/Contents/MacOS/Cursor" }
	a, err := Find(CursorLocalID)
	if err != nil {
		t.Fatal(err)
	}
	if len(a.Fields) == 0 || a.Wired() {
		t.Fatalf("fields %d, wired %v before connecting", len(a.Fields), a.Wired())
	}
	how, err := a.ConnectHow()
	if err != nil || how.How != "magpie" || !a.Wired() {
		t.Fatalf("connect: %+v %v, wired %v", how, err, a.Wired())
	}
	want := map[string]string{"CURSOR_LOCAL_AGENT_BASE_URL": gateway.URL() + "/v1", "CURSOR_LOCAL_AGENT_API_KEY": gateway.TokenFor(CursorLocalID)}
	if len(set) != 1 || set[0]["CURSOR_LOCAL_AGENT_BASE_URL"] != want["CURSOR_LOCAL_AGENT_BASE_URL"] || set[0]["CURSOR_LOCAL_AGENT_API_KEY"] != want["CURSOR_LOCAL_AGENT_API_KEY"] {
		t.Fatalf("set %v, want %v", set, want)
	}
	if a.Launch() == "" {
		t.Error("the command to start it from a shell is gone")
	}

	// served again: set again
	cursorLocalAgain()
	if len(set) != 2 || set[1]["CURSOR_LOCAL_AGENT_API_KEY"] != want["CURSOR_LOCAL_AGENT_API_KEY"] {
		t.Fatalf("not set again when served: %v", set)
	}

	if err := a.Disconnect(); err != nil || a.Wired() {
		t.Fatalf("disconnect: %v, wired %v", err, a.Wired())
	}
	if len(set) != 3 || !maps.Equal(set[2], map[string]string{"CURSOR_LOCAL_AGENT_BASE_URL": "", "CURSOR_LOCAL_AGENT_API_KEY": ""}) {
		t.Fatalf("not cleared: %v", set)
	}
	// off, a serve sets nothing
	cursorLocalAgain()
	if len(set) != 3 {
		t.Fatalf("set while off: %v", set)
	}
}

// Its effort (#1003), which neither its environment nor, for most models,
// its app can say, is picked in its row among the levels the models it
// lists have, the default first: kept in magpie for the gateway to ask, and
// offered only while it is connected and something it lists reasons.
func TestCursorLocalEffort(t *testing.T) {
	syncHome(t)
	oldEnv, oldApp := cursorLocalUserEnv, cursorLocalApp
	t.Cleanup(func() { cursorLocalUserEnv, cursorLocalApp = oldEnv, oldApp })
	cursorLocalUserEnv = func(map[string]string) error { return nil }
	cursorLocalApp = func() string { return "/Applications/Cursor Private Inference.app/Contents/MacOS/Cursor" }
	if err := provider.Save(provider.Provider{ID: "plain", Name: "Plain", Chat: "https://plain.test/v1", Key: "key", Models: []string{"gpt-4o-mini"}}); err != nil {
		t.Fatal(err)
	}
	a, err := Find(CursorLocalID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.ConnectHow(); err != nil || !a.Wired() {
		t.Fatalf("connect: %v, wired %v", err, a.Wired())
	}
	field := func() Field {
		t.Helper()
		for _, f := range a.Fields {
			if f.Key == "effort" {
				return f
			}
		}
		t.Fatal("no effort field")
		return Field{}
	}
	values := func() []string {
		var out []string
		for _, o := range field().Options(a.Values()) {
			out = append(out, o.Value)
		}
		return out
	}
	if got := values(); got != nil {
		t.Fatalf("offered %q with no model that reasons", got)
	}
	if err := provider.Save(provider.Provider{ID: "think", Name: "Think", Chat: "https://think.test/v1", Key: "key", Models: []string{"gpt-5.5", "switch-only"}}); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive("think", "https://think.test/v1", []catalog.Model{
		{ID: "gpt-5.5", Efforts: []string{"xhigh", "minimal", "low", "medium", "high", "ultra"}},
		{ID: "switch-only", Reasoning: true},
	}); err != nil {
		t.Fatal(err)
	}
	if got := values(); !slices.Equal(got, []string{"", "minimal", "low", "medium", "high", "xhigh"}) {
		t.Fatalf("offered %q", got)
	}
	// a model that reasons with no levels known: the three every vendor takes
	if err := provider.SetHiddenModels(CursorLocalID, []string{"think/gpt-5.5"}); err != nil {
		t.Fatal(err)
	}
	if got := values(); !slices.Equal(got, []string{"", "low", "medium", "high"}) {
		t.Fatalf("with gpt-5.5 hidden, offered %q", got)
	}

	if err := a.Apply("effort", "high"); err != nil {
		t.Fatal(err)
	}
	if got, kept := a.Values()["effort"], provider.AgentEffort(CursorLocalID); got != "high" || kept != "high" {
		t.Fatalf("picked high: shown %q, kept %q", got, kept)
	}
	if err := field().Set("hard"); err == nil {
		t.Fatal("a word that isn't a level was kept")
	}
	if err := a.Apply("effort", ""); err != nil || provider.AgentEffort(CursorLocalID) != "" {
		t.Fatalf("back to the default: %v, kept %q", err, provider.AgentEffort(CursorLocalID))
	}

	// not connected: nothing to pick
	if err := a.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if got := values(); got != nil {
		t.Fatalf("offered %q while not connected", got)
	}
}

// TestCursorLocalFoundWhereInstalled: the build installed outside the apps
// folders (a folder picked in its Windows installer, which Windows' list
// of installed programs names) and its Linux AppImage, as downloaded, are
// found; regular Cursor's AppImage isn't (#1254).
func TestCursorLocalFoundWhereInstalled(t *testing.T) {
	root, elsewhere := t.TempDir(), filepath.Join(t.TempDir(), "D", "Cursor PI")
	// the Windows install's layout, as its 3.24.9 user setup leaves it
	res := filepath.Join(elsewhere, "resources", "app")
	if err := os.MkdirAll(res, 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(res, "product.json"), []byte(`{"nameShort":"Cursor Private Inference","nameLong":"Cursor Private Inference","applicationName":"cursor","dataFolderName":".cursor","win32DirName":"cursor"}`), 0o644)
	os.WriteFile(filepath.Join(elsewhere, "Cursor Private Inference.exe"), nil, 0o755)
	if got := findCursorLocal([]string{root}); got != "" {
		t.Fatalf("found %q with nothing in the apps folder", got)
	}
	if got := findCursorLocal([]string{root}, filepath.Join(root, "gone"), elsewhere); filepath.Dir(got) != elsewhere {
		t.Fatalf("installed in a folder of the user's: found %q, want a program in %q", got, elsewhere)
	}

	os.WriteFile(filepath.Join(root, "Cursor-3.24.9-x86_64.AppImage"), nil, 0o755)
	if got := findCursorLocal([]string{root}); got != "" {
		t.Fatalf("regular Cursor's AppImage found as it: %q", got)
	}
	img := filepath.Join(root, "Cursor_Private_Inference-3.24.9-x86_64.AppImage")
	os.WriteFile(img, nil, 0o755)
	if got := findCursorLocal([]string{root}); got != img {
		t.Fatalf("its AppImage: found %q, want %q", got, img)
	}
}

// From 3.35.4 the build takes no endpoint from the variables, so connecting
// it does nothing: its row says so, connected or not, and connecting it
// says so in place of "now set for your user" (#10521, CyberBenQG on X).
// The version is read where each system keeps it, and again once the app
// updated itself.
func TestCursorLocalSaysItsVersionLimit(t *testing.T) {
	old := cursorLocalApp
	t.Cleanup(func() { cursorLocalApp = old })
	a := cursorLocal()
	root, at := t.TempDir(), time.Now().Add(-time.Hour)
	product := func(res, version string) {
		t.Helper()
		if err := os.MkdirAll(res, 0o755); err != nil {
			t.Fatal(err)
		}
		f := filepath.Join(res, "product.json")
		if err := os.WriteFile(f, []byte(`{"nameShort":"Cursor Private Inference","applicationName":"cursor","version":"`+version+`","extra":{"version":"9.9.9"}}`), 0o644); err != nil {
			t.Fatal(err)
		}
		at = at.Add(time.Minute) // each update is a file of another time
		if err := os.Chtimes(f, at, at); err != nil {
			t.Fatal(err)
		}
	}
	mac, dir := filepath.Join(root, "Cursor Private Inference.app"), filepath.Join(root, "Cursor PI")
	for _, layout := range []struct{ res, exe string }{
		{filepath.Join(mac, "Contents", "Resources", "app"), filepath.Join(mac, "Contents", "MacOS", "Cursor")},
		{filepath.Join(dir, "resources", "app"), filepath.Join(dir, "Cursor Private Inference.exe")},
	} {
		cursorLocalApp = func() string { return layout.exe }
		for _, c := range []struct {
			version        string
			limit, connect bool // said on the row, and when connected
		}{
			{"3.24.9", false, false}, {"3.34.23", false, false},
			{"3.35.4", true, true}, {"3.35.19", true, true}, {"3.36.4", true, true}, {"4.0.0", true, true},
			// no version to go by: the words name theirs, and connecting
			// still says to open it again
			{"", true, false}, {"nightly", true, false},
		} {
			product(layout.res, c.version)
			if got := a.Limit() != ""; got != c.limit {
				t.Errorf("%s at %q: limit said %v, want %v", layout.exe, c.version, got, c.limit)
			}
			n := a.Notice()
			if got := n == string(noticeCursorLocalLimit); got != c.connect {
				t.Errorf("%s at %q: connecting says %q", layout.exe, c.version, n)
			}
			if c.connect == strings.Contains(n, "open it again") {
				t.Errorf("%s at %q: connecting says %q", layout.exe, c.version, n)
			}
		}
	}
	for name, limit := range map[string]bool{"Cursor_Private_Inference-3.34.23-x86_64.AppImage": false, "Cursor_Private_Inference-3.36.4-x86_64.AppImage": true} {
		cursorLocalApp = func() string { return filepath.Join(root, name) }
		if got := a.Limit() != ""; got != limit {
			t.Errorf("%s: limit said %v, want %v", name, got, limit)
		}
	}
	cursorLocalApp = func() string { return "" }
	if got := a.Limit(); got != "" {
		t.Errorf("said of an app that isn't there: %q", got)
	}
}

// cursorSession is the user's session for a test: what magpie sets and
// clears shows here, and nothing of the computer's is touched.
type cursorSession struct {
	sync.Mutex
	vars   map[string]string
	writes int
	unread error // what reading it fails with
}

func (s *cursorSession) now() map[string]string {
	s.Lock()
	defer s.Unlock()
	return maps.Clone(s.vars)
}

func (s *cursorSession) put(k, v string) {
	s.Lock()
	defer s.Unlock()
	s.vars[k] = v
}

// cursorInstalled is a home with Cursor Private Inference in it and no
// config of the user's; install puts another version of it there.
func cursorInstalled(t *testing.T, version string) (s *cursorSession, a *Agent, install func(version string)) {
	t.Helper()
	home, _ := codexHome(t, "", "")
	t.Setenv("MAGPIE_ADDR", "")
	t.Setenv(testenv.Marker, home) // the computer's own folders, under it
	t.Setenv(proc.CursorConfigVar, "")
	if runtime.GOOS != "windows" {
		testenv.LoginShell(t, t.TempDir(), nil, nil) // not this computer's
	}
	setPort(t, 3591)
	s = &cursorSession{vars: map[string]string{}}
	oldEnv, oldHas, oldApp := cursorLocalUserEnv, cursorLocalUserHas, cursorLocalApp
	t.Cleanup(func() {
		cursorLocalUserEnv, cursorLocalUserHas, cursorLocalApp = oldEnv, oldHas, oldApp
		cursorLocalFailed = time.Time{}
	})
	cursorLocalUserEnv = func(env map[string]string) error {
		s.Lock()
		defer s.Unlock()
		s.writes++
		for k, v := range env {
			if v == "" {
				delete(s.vars, k)
			} else {
				s.vars[k] = v
			}
		}
		return nil
	}
	cursorLocalUserHas = func() (map[string]string, error) {
		if s.unread != nil {
			return nil, s.unread
		}
		return s.now(), nil
	}
	dir := filepath.Join(home, "Cursor Private Inference.app", "Contents")
	cursorLocalApp = func() string { return filepath.Join(dir, "MacOS", "Cursor") }
	at := time.Now().Add(-time.Hour)
	install = func(version string) {
		t.Helper()
		f := filepath.Join(dir, "Resources", "app", "product.json")
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		tmp := f + ".new"
		if err := os.WriteFile(tmp, []byte(`{"nameShort":"Cursor Private Inference","applicationName":"cursor","version":"`+version+`"}`), 0o644); err != nil {
			t.Fatal(err)
		}
		at = at.Add(time.Minute) // each update is a file of another time
		if err := os.Chtimes(tmp, at, at); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(tmp, f); err != nil {
			t.Fatal(err)
		}
	}
	install(version)
	a, err := Find(CursorLocalID)
	if err != nil {
		t.Fatal(err)
	}
	return s, a, install
}

// The two variables are set for the versions that use the gateway and for
// no other: connecting 3.35.4 or later sets neither, the app's update to
// one clears them when the row is next read, and going back to 3.34.23
// sets them again with the row as the user left it. The command that
// starts the app has the key only for a version that uses it. A version
// that can't be read leaves things as they are.
func TestCursorLocalVarsFollowTheVersion(t *testing.T) {
	want := map[string]string{"CURSOR_LOCAL_AGENT_BASE_URL": "http://127.0.0.1:3591/v1", "CURSOR_LOCAL_AGENT_API_KEY": gateway.TokenFor(CursorLocalID)}
	for version, sets := range map[string]bool{"3.34.23": true, "3.35.4": false, "3.36.4": false, "": true} {
		t.Run("connect "+version, func(t *testing.T) {
			s, a, _ := cursorInstalled(t, version)
			if _, err := a.ConnectHow(); err != nil || !a.Wired() {
				t.Fatalf("connect: %v, wired %v", err, a.Wired())
			}
			if got := s.now(); sets != maps.Equal(got, want) || !sets && len(got) != 0 {
				t.Errorf("the session has %v", got)
			}
			cmd := a.Launch()
			if strings.Contains(cmd, want["CURSOR_LOCAL_AGENT_API_KEY"]) != sets || (cmd != "") != sets {
				t.Errorf("the command that starts it: %q", cmd)
			}
			note := a.Fields[0].Options(nil)[0].Note
			if (note != "") != sets {
				t.Errorf("the row says %q", note)
			}
			// served again, the port moved: the same answer
			cursorLocalAgain()
			if got := s.now(); sets != maps.Equal(got, want) || !sets && len(got) != 0 {
				t.Errorf("served again, the session has %v", got)
			}
			if err := a.Disconnect(); err != nil || a.Wired() || len(s.now()) != 0 {
				t.Errorf("disconnect: %v, wired %v, the session has %v", err, a.Wired(), s.now())
			}
		})
	}

	s, a, install := cursorInstalled(t, "3.34.23")
	if _, err := a.ConnectHow(); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		version string
		sets    bool
	}{{"3.36.4", false}, {"nightly", false}, {"3.34.23", true}, {"nightly", true}, {"3.35.4", false}, {"3.34.23", true}} {
		install(step.version)
		writes := s.writes
		for range 3 {
			a.Limit() // the row is read, over and over
		}
		if got := s.now(); step.sets != maps.Equal(got, want) || !step.sets && len(got) != 0 || !a.Wired() {
			t.Fatalf("at %q the session has %v, wired %v", step.version, got, a.Wired())
		}
		if s.writes > writes+1 {
			t.Errorf("at %q the session was written %d times", step.version, s.writes-writes)
		}
		cursorLocalAgain()
		if got := s.now(); step.sets != maps.Equal(got, want) || !step.sets && len(got) != 0 {
			t.Fatalf("served again at %q the session has %v", step.version, got)
		}
	}
}

// A config of the user's own that sends 3.35.4 and later to magpie's
// gateway with the key magpie sets goes on working (lcssos in #10521): the
// variables stay, and the row doesn't say that version no longer uses the
// gateway. A config with the key for an endpoint elsewhere, or that can't
// be read, isn't magpie's.
func TestCursorLocalKeepsItsVarsForOwnConfig(t *testing.T) {
	const mine = "[model_providers.magpie]\nname = \"magpie\"\nbase_url = \"http://127.0.0.1:3591/v1\"\nenv_key = \"CURSOR_LOCAL_AGENT_API_KEY\"\n"
	model := func(more string) string {
		return "\n[model.\"deepseek/deepseek-chat\"]\nmodel_provider = \"magpie\"\n" + more
	}
	for _, c := range []struct {
		name, config string
		keeps        bool
	}{
		{"at magpie", mine + model(""), true},
		{"with a byte order mark", "\ufeff" + mine, true},
		{"lcssos's", "[models]\nauto_review_with_turn_model = true\n\n[features]\nweb_fetch = true\n\n[model_providers.magpie]\nbase_url = \"http://127.0.0.1:3591/v1\"\nenv_key = [\"CURSOR_LOCAL_AGENT_API_KEY\", \"ANTHROPIC_AUTH_TOKEN\"]\napi_backend = \"chat_completions\"\nshow_listed_models = true\n", true},
		{"on localhost", strings.Replace(mine, "127.0.0.1", "localhost", 1), true},
		{"a list of keys", strings.Replace(mine, `"CURSOR_LOCAL_AGENT_API_KEY"`, `["MY_KEY", "CURSOR_LOCAL_AGENT_API_KEY"]`, 1), true},
		{"another provider with a key of its own", mine + "\n[model_providers.other]\nbase_url = \"https://llm.example.test/v1\"\nenv_key = \"OTHER_KEY\"\n", true},
		{"elsewhere", strings.Replace(mine, "http://127.0.0.1:3591", "https://llm.example.test", 1), false},
		{"another port here", strings.Replace(mine, "3591", "11434", 1), false},
		{"a name that only begins as this computer", strings.Replace(mine, "127.0.0.1:3591", "127.0.0.1:3591@llm.example.test", 1), false},
		{"another key at magpie", strings.Replace(mine, "CURSOR_LOCAL_AGENT_API_KEY", "MY_KEY", 1), false},
		{"a model of it elsewhere", mine + model("base_url = \"https://llm.example.test/v1\"\n"), false},
		{"its requests elsewhere", mine + "api_base_url = \"https://llm.example.test/v1\"\n", false},
		{"a second one elsewhere", mine + "\n[model_providers.other]\nbase_url = \"https://llm.example.test/v1\"\nenv_key = \"CURSOR_LOCAL_AGENT_API_KEY\"\n", false},
		{"not TOML", mine + "[model", false},
		{"not a config's shape", strings.Replace(mine, `"http://127.0.0.1:3591/v1"`, "3591", 1), false},
		{"empty", "", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, a, install := cursorInstalled(t, "3.34.23")
			if _, err := a.ConnectHow(); err != nil {
				t.Fatal(err)
			}
			system := cursorLocalConfig(false)
			if !strings.HasPrefix(system, os.Getenv("HOME")) {
				t.Fatalf("the computer's own config is read: %s", system)
			}
			own := filepath.Join(t.TempDir(), "own.toml")
			check := func(where string, keeps bool) {
				t.Helper()
				if got := a.Limit() == ""; got != keeps {
					t.Errorf("%s: the row says the limit %v, want %v", where, !got, !keeps)
				}
				if got := s.now(); (len(got) == 2) != keeps || !keeps && len(got) != 0 {
					t.Errorf("%s: the session has %v, kept wanted %v", where, got, keeps)
				}
				if got := a.Launch() != ""; got != keeps {
					t.Errorf("%s: the command is there %v, want %v", where, got, keeps)
				}
				if got := a.Notice() != string(noticeCursorLocalLimit); got != keeps {
					t.Errorf("%s: connecting says %q", where, a.Notice())
				}
			}
			for _, p := range []string{system, own} {
				if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, []byte(c.config), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			install("3.36.4")
			check("the computer's", c.keeps)
			if err := os.Remove(system); err != nil {
				t.Fatal(err)
			}
			check("none", false)
			t.Setenv(proc.CursorConfigVar, own)
			check("the variable's", c.keeps)
		})
	}

	// the variable's comes before the computer's, there or not
	s, a, install := cursorInstalled(t, "3.34.23")
	system := cursorLocalConfig(false)
	os.MkdirAll(filepath.Dir(system), 0o755)
	if err := os.WriteFile(system, []byte(mine), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := a.ConnectHow(); err != nil {
		t.Fatal(err)
	}
	install("3.35.4")
	if a.Limit() != "" || len(s.now()) != 2 {
		t.Fatalf("the computer's config: the session has %v", s.now())
	}
	// a relative path is the app's to resolve, not from magpie's folder
	t.Chdir(t.TempDir())
	if err := os.WriteFile("private-inference.toml", []byte(mine), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{filepath.Join(t.TempDir(), "gone.toml"), "private-inference.toml"} {
		t.Setenv(proc.CursorConfigVar, p)
		if a.Limit() == "" || len(s.now()) != 0 {
			t.Errorf("%s: the session has %v", p, s.now())
		}
	}
}

// The config's place may be set in the shell's profile only, which magpie
// opened from the Dock doesn't have: the login shell is asked before
// anything is cleared.
func TestCursorLocalOwnConfigFromTheShell(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the registry's is read there")
	}
	s, a, install := cursorInstalled(t, "3.34.23")
	if _, err := a.ConnectHow(); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	own, sh := filepath.Join(dir, "own.toml"), filepath.Join(dir, "shell")
	if err := os.WriteFile(own, []byte("[model_providers.magpie]\nbase_url = \"http://127.0.0.1:3591/v1\"\nenv_key = \"CURSOR_LOCAL_AGENT_API_KEY\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	testenv.Program(t, sh, "#!/bin/sh\nCURSOR_PRIVATE_INFERENCE_CONFIG='"+own+"'; export CURSOR_PRIVATE_INFERENCE_CONFIG\neval \"$2\"\n")
	t.Setenv("SHELL", sh)
	install("3.36.4")
	if got := a.Limit(); got != "" || len(s.now()) != 2 || s.writes != 1 {
		t.Errorf("the row says %q, the session has %v after %d writes", got, s.now(), s.writes)
	}
}

// Only what magpie set is cleared: a value the user put in its place since
// stays, at an update and at a disconnect. When what is set can't be read
// nothing is cleared, and it is tried again.
func TestCursorLocalClearsOnlyItsOwn(t *testing.T) {
	const key = "CURSOR_LOCAL_AGENT_API_KEY"
	users := map[string]string{key: "sk-user"}
	for _, how := range []string{"an update", "disconnected"} {
		s, a, install := cursorInstalled(t, "3.34.23")
		if _, err := a.ConnectHow(); err != nil {
			t.Fatal(err)
		}
		s.put(key, "sk-user")
		if how == "disconnected" {
			if err := a.Disconnect(); err != nil {
				t.Fatal(err)
			}
		} else {
			install("3.36.4")
			a.Limit()
		}
		if got := s.now(); !maps.Equal(got, users) {
			t.Errorf("%s: the session has %v, want the user's %v", how, got, users)
		}
	}

	// set by the user before the build is connected at all
	s, a, _ := cursorInstalled(t, "3.36.4")
	s.put(key, "sk-user")
	if _, err := a.ConnectHow(); err != nil {
		t.Fatal(err)
	}
	cursorLocalAgain()
	if err := a.Disconnect(); err != nil || !maps.Equal(s.now(), users) {
		t.Errorf("connected and off again (%v): the session has %v", err, s.now())
	}

	s, a, install := cursorInstalled(t, "3.34.23")
	if _, err := a.ConnectHow(); err != nil {
		t.Fatal(err)
	}
	s.unread = errors.New("no session to ask")
	install("3.36.4")
	a.Limit()
	if len(s.now()) != 2 || !a.Wired() {
		t.Fatalf("cleared with the session unread: %v", s.now())
	}
	if err := a.Disconnect(); err == nil || !a.Wired() {
		t.Errorf("turned off with the session unread: %v, wired %v", err, a.Wired())
	}
	s.unread = nil
	a.Limit()
	if len(s.now()) != 2 {
		t.Errorf("tried again at once: %v", s.now())
	}
	cursorLocalFailed = cursorLocalFailed.Add(-2 * time.Minute)
	a.Limit()
	if len(s.now()) != 0 {
		t.Errorf("not tried again: %v", s.now())
	}
}

// The disconnect preview works on a copy of the files, not of the user's
// session: there neither the row being read nor the disconnect reads or
// changes the variables.
func TestCursorLocalPreviewLeavesTheSession(t *testing.T) {
	s, a, install := cursorInstalled(t, "3.34.23")
	if _, err := a.ConnectHow(); err != nil {
		t.Fatal(err)
	}
	install("3.36.4")
	reads, has := 0, cursorLocalUserHas
	cursorLocalUserHas = func() (map[string]string, error) { reads++; return has() }
	t.Cleanup(func() { disconnectDryRun.Store(false) })
	disconnectDryRun.Store(true)
	a.Limit()
	if set, _, err := cursorLocalNoted(); err != nil || len(set) != 2 {
		t.Errorf("the row read in the preview: the note has %v (%v)", set, err)
	}
	if err := a.Disconnect(); err != nil || a.Wired() {
		t.Errorf("disconnect in the preview: %v, wired %v", err, a.Wired())
	}
	if reads != 0 || s.writes != 1 || len(s.now()) != 2 {
		t.Errorf("the session was read %d times and written %d, and has %v", reads, s.writes-1, s.now())
	}
}

// The app updates itself while magpie serves and nobody reads its row: the
// variables are cleared all the same, and the watch ends with the gateway.
func TestCursorLocalUpdateSeenWhileServing(t *testing.T) {
	s, a, install := cursorInstalled(t, "3.34.23")
	if _, err := a.ConnectHow(); err != nil {
		t.Fatal(err)
	}
	was := cursorLocalEvery
	cursorLocalEvery = 5 * time.Millisecond
	ctx, end := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); KeepCursorLocalEnv(ctx) }()
	defer func() { end(); <-done; cursorLocalEvery = was }()
	has := func(n int) {
		t.Helper()
		for end := time.Now().Add(30 * time.Second); len(s.now()) != n; time.Sleep(5 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("the session has %v, want %d of them", s.now(), n)
			}
		}
	}
	has(2)
	install("3.36.4")
	has(0)
	install("3.34.23")
	has(2)
}
