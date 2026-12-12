package agent

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
)

// nextaiUser is config.json of a NextAI Translator on a provider and model
// of the user's own: DeepSeek through OpenAI's engine's own address, a key
// list, a custom model, and settings magpie never touches, laid out as
// NextAI's webview writes it (JSON.stringify, no spaces).
const nextaiUser = `{"provider":"OpenAI","apiURL":"https://api.deepseek.com","apiURLPath":"/chat/completions","apiKeys":"sk-a,sk-b","apiModel":"__custom__","customModelName":"deepseek-chat","defaultTargetLanguage":"zh-Hans","hotkey":"CmdOrCtrl+Alt+D","themeType":"followTheSystem","future":{"x":1}}`

// nextaiSandbox is a home with NextAI's config folder where this OS's
// NextAI keeps it, holding body as config.json ("" for none).
func nextaiSandbox(t *testing.T, body string) (home, path string) {
	t.Helper()
	home = syncHome(t)
	dir, _ := nextaiDirs(home, filepath.Join(home, ".config"))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path = filepath.Join(dir, "config.json")
	if body != "" {
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return home, path
}

func nextaiRead(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// NextAI Translator: Connect points its OpenAI engine at the gateway with
// NextAI's own key and the model picked, every other setting kept byte for
// byte; a sync with nothing new writes nothing, and follows the gateway
// when it moves; Disconnect puts each of the five keys back as it was.
func TestNextAIConnect(t *testing.T) {
	home, path := nextaiSandbox(t, nextaiUser)
	if !slices.ContainsFunc(All(), func(x *Agent) bool {
		return x.ID == "nextai-translator" && x.Name == "NextAI Translator" && x.Icon == "nextai-translator"
	}) {
		t.Fatal("NextAI Translator is not among the agents")
	}
	a := nextai(home, filepath.Join(home, ".config"))
	if a.Path != path || a.Dir != filepath.Dir(path) {
		t.Fatalf("path %s, dir %s", a.Path, a.Dir)
	}
	if !a.Detected() {
		t.Fatal("NextAI not found by its config folder")
	}
	f := a.Field("model")
	if f.Get() != "deepseek-chat" {
		t.Fatalf("the user's custom model reads %q", f.Get())
	}
	var vals []string
	for _, o := range f.Options(a.Values()) {
		vals = append(vals, o.Value)
	}
	if !slices.Contains(vals, "deepseek-chat") || !slices.Contains(vals, "relay/glm-4.6") {
		t.Fatalf("options: %v", vals)
	}
	if a.Wired() {
		t.Fatal("wired before Connect")
	}

	for range 2 { // twice: the user's settings are kept aside once
		if err := a.Pick("model", "relay/glm-4.6"); err != nil {
			t.Fatal(err)
		}
	}
	gw := gateway.URL()
	got := nextaiRead(t, path)
	for k, want := range map[string]string{
		"provider": "OpenAI", "apiURL": gw, "apiURLPath": "/v1/chat/completions",
		"apiKeys": agentKeyAt(nextaiID, gw), "apiModel": "relay/glm-4.6",
	} {
		if g := gjson.Get(got, k).String(); g != want || want == "" {
			t.Fatalf("%s = %q, want %q\n%s", k, g, want, got)
		}
	}
	for _, k := range []string{"customModelName", "defaultTargetLanguage", "hotkey", "themeType", "future"} {
		if gjson.Get(got, k).Raw != gjson.Get(nextaiUser, k).Raw {
			t.Fatalf("%s changed:\n%s", k, got)
		}
	}
	if f.Get() != "relay/glm-4.6" || !a.Wired() || a.Check() != "" {
		t.Fatalf("connected: %q wired %v check %q", f.Get(), a.Wired(), a.Check())
	}

	// nothing new: nothing written
	stamp := time.Now().Add(-time.Hour).Truncate(time.Second)
	os.Chtimes(path, stamp, stamp)
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(path); !fi.ModTime().Equal(stamp) {
		t.Fatal("a sync with nothing new wrote config.json")
	}
	// the gateway moves: the address and the key follow it
	t.Setenv("MAGPIE_ADDR", "127.0.0.1:43999")
	gw2 := gateway.URL()
	if gw2 == gw {
		t.Fatal("the gateway didn't move")
	}
	if a.Check() == "" {
		t.Fatal("no word of the gateway's old address")
	}
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	got = nextaiRead(t, path)
	if gjson.Get(got, "apiURL").String() != gw2 || gjson.Get(got, "apiKeys").String() != agentKeyAt(nextaiID, gw2) || a.Check() != "" {
		t.Fatalf("after the move:\n%s\ncheck %q", got, a.Check())
	}

	if err := a.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if got := nextaiRead(t, path); got != nextaiUser {
		t.Fatalf("after Disconnect:\n%s\nwant\n%s", got, nextaiUser)
	}
	if a.Wired() || f.Get() != "deepseek-chat" {
		t.Fatalf("after Disconnect: wired %v, model %q", a.Wired(), f.Get())
	}
	if len(peek("nextai:"+path+":was", "nextai:"+path+":new")) != 0 {
		t.Fatal("the stash kept the user's settings after Disconnect")
	}
}

// jsonSame says whether two JSON objects hold the same keys and values,
// each value compared as written.
func jsonSame(t *testing.T, a, b string) bool {
	t.Helper()
	ma, mb := gjson.Parse(a).Map(), gjson.Parse(b).Map()
	if len(ma) != len(mb) {
		return false
	}
	for k, v := range ma {
		if w, ok := mb[k]; !ok || v.Raw != w.Raw {
			return false
		}
	}
	return true
}

// A NextAI that hasn't saved a setting yet has a folder and no
// config.json: magpie's settings go in a config.json of their own, and a
// Disconnect takes the file out again. One where the user had only some of
// the five keys gets back only those.
func TestNextAIFreshConfig(t *testing.T) {
	home, path := nextaiSandbox(t, "")
	a := nextai(home, filepath.Join(home, ".config"))
	if !a.Detected() {
		t.Fatal("NextAI's empty folder isn't found")
	}
	if err := a.Pick("model", "relay/glm-4.6"); err != nil {
		t.Fatal(err)
	}
	if gjson.Get(nextaiRead(t, path), "apiModel").String() != "relay/glm-4.6" {
		t.Fatal("no config.json written")
	}
	if err := a.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("magpie's config.json left after Disconnect: %v", err)
	}

	// some keys of the user's, and a setting NextAI wrote while connected
	own := `{"provider":"OpenAI","apiKeys":"sk-own","themeType":"dark"}`
	os.WriteFile(path, []byte(own), 0o644)
	if err := a.Pick("model", "relay/glm-4.6"); err != nil {
		t.Fatal(err)
	}
	b := nextaiRead(t, path)
	b = b[:len(b)-1] + `,"hotkey":"Alt+T"}`
	os.WriteFile(path, []byte(b), 0o644)
	if err := a.Disconnect(); err != nil {
		t.Fatal(err)
	}
	want := `{"provider":"OpenAI","apiKeys":"sk-own","themeType":"dark","hotkey":"Alt+T"}`
	if got := nextaiRead(t, path); !jsonSame(t, got, want) {
		t.Fatalf("after Disconnect:\n%s\nwant\n%s", got, want)
	}
}

// A NextAI that last ran as a build of the older name keeps its settings
// in xyz.yetone.apps.nextai-translator, and moves that folder to the
// current name at its next start only while the current one isn't there:
// magpie making the folder would leave the user's settings behind.
func TestNextAIOldFolderNotLeftBehind(t *testing.T) {
	home := syncHome(t)
	dir, old := nextaiDirs(home, filepath.Join(home, ".config"))
	os.MkdirAll(old, 0o755)
	os.WriteFile(filepath.Join(old, "config.json"), []byte(nextaiUser), 0o644)
	a := nextai(home, filepath.Join(home, ".config"))
	if !a.Detected() {
		t.Fatal("NextAI's old folder isn't found")
	}
	if err := a.Pick("model", "relay/glm-4.6"); !errors.Is(err, errNextAIMove) {
		t.Fatalf("Connect with the settings in the old folder: %v", err)
	}
	if isDir(dir) {
		t.Fatal("magpie made the new folder before NextAI moved the old one")
	}
	if got := nextaiRead(t, filepath.Join(old, "config.json")); got != nextaiUser {
		t.Fatalf("the old folder's config changed:\n%s", got)
	}
}

// A model of the user's own spelled vendor/model (OpenRouter's ids) is
// theirs while magpie hasn't connected NextAI: not taken for magpie's, and
// a Disconnect leaves it be. Switched off OpenAI's engine after Connect,
// NextAI isn't on magpie either.
func TestNextAIOwnSlashModelIsTheirs(t *testing.T) {
	own := `{"provider":"OpenAI","apiURL":"https://openrouter.ai/api","apiURLPath":"/v1/chat/completions","apiKeys":"sk-or","apiModel":"relay/glm-4.6"}`
	home, path := nextaiSandbox(t, own)
	a := nextai(home, filepath.Join(home, ".config"))
	if a.Wired() || a.Check() != "" || a.Notice() != "" {
		t.Fatalf("the user's own model read as magpie's: wired %v check %q", a.Wired(), a.Check())
	}
	stamp := time.Now().Add(-time.Hour).Truncate(time.Second)
	os.Chtimes(path, stamp, stamp)
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if err := a.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(path); !fi.ModTime().Equal(stamp) || nextaiRead(t, path) != own {
		t.Fatal("the user's own settings were written")
	}

	if err := a.Pick("model", "relay/glm-4.6"); err != nil {
		t.Fatal(err)
	}
	// the user picks Ollama's engine in NextAI
	b := nextaiRead(t, path)
	os.WriteFile(path, []byte(regexp.MustCompile(`"provider":"OpenAI"`).ReplaceAllString(b, `"provider":"Ollama"`)), 0o644)
	if a.Wired() || a.Check() != "" {
		t.Fatal("NextAI on its Ollama engine read as on magpie")
	}
}

// The config folder is NextAI's per OS: Application Support on macOS,
// %APPDATA% on Windows, the XDG config folder elsewhere.
func TestNextAIConfigFolder(t *testing.T) {
	home := syncHome(t)
	cfg := filepath.Join(home, "xdg")
	dir, old := nextaiDirs(home, cfg)
	var base string
	switch runtime.GOOS {
	case "darwin":
		base = filepath.Join(home, "Library", "Application Support")
	case "windows":
		base = os.Getenv("APPDATA")
	default:
		base = cfg
	}
	if dir != filepath.Join(base, "xyz.yetone.apps.openai-translator") || old != filepath.Join(base, "xyz.yetone.apps.nextai-translator") {
		t.Fatalf("%s, %s (base %s)", dir, old, base)
	}
}

// While NextAI runs on the settings it read at start, the row says to
// restart it and offers a Restart on macOS; NextAI closed, it says
// nothing.
func TestNextAIRestart(t *testing.T) {
	home := restartSandbox(t)
	// NextAI's folder on Windows is under APPDATA, and magpie's own
	// settings with it: the provider goes in again where they now are
	t.Setenv("APPDATA", filepath.Join(home, "AppData", "Roaming"))
	if err := provider.Save(provider.Provider{ID: "deepseek", Name: "DeepSeek", Chat: "https://api.deepseek.com/v1", Key: "k", Models: []string{"pro"}}); err != nil {
		t.Fatal(err)
	}
	dir, _ := nextaiDirs(home, filepath.Join(home, ".config"))
	os.MkdirAll(dir, 0o755)
	path := filepath.Join(dir, "config.json")
	os.WriteFile(path, []byte(nextaiUser), 0o644)
	apps := filepath.Join(home, "Applications")
	bundle := macApp(t, apps, "NextAI Translator.app", "xyz.yetone.apps.openai-translator", "app")
	restartOnMac = true
	appFolders = func() []string { return []string{apps} }
	if restartApps[nextaiID].mac.id != nextaiMac.id {
		t.Fatal("no Restart of NextAI Translator.app")
	}
	start := time.Now().Add(-time.Hour)
	exe := filepath.Join(bundle, "Contents", "MacOS", "app")
	// the patterns are a Mac's and Linux's process lines, with forward
	// slashes, also when the test runs on Windows
	cmd := filepath.ToSlash(exe)
	running = func(pat string) []runningProc {
		if regexp.MustCompile(pat).MatchString(cmd) {
			return []runningProc{{time.Since(start), exe}}
		}
		return nil
	}
	open := true
	wasRunning := Running
	Running = func(pats ...string) bool {
		for _, p := range pats {
			if open && regexp.MustCompile(p).MatchString(cmd) {
				return true
			}
		}
		return false
	}
	t.Cleanup(func() { Running = wasRunning })
	reads := func(cmd string) bool {
		return slices.ContainsFunc(nextaiProc, func(p string) bool { return regexp.MustCompile(p).MatchString(cmd) })
	}
	for _, cmd := range []string{"/Applications/NextAI Translator.app/Contents/MacOS/app", "/usr/bin/app", "app"} {
		if !reads(cmd) {
			t.Fatalf("%s doesn't read as NextAI", cmd)
		}
	}
	for _, cmd := range []string{"/usr/bin/apps", "/opt/myapp", "/Applications/Other.app/Contents/MacOS/app", "/usr/bin/app-server"} {
		if reads(cmd) {
			t.Fatalf("%s reads as NextAI", cmd)
		}
	}

	a := nextai(home, filepath.Join(home, ".config"))
	if a.AppBehind() != nil || a.Notice() != "" {
		t.Fatal("a Restart or notice before magpie changed anything")
	}
	if err := a.Pick("model", "deepseek/pro"); err != nil {
		t.Fatal(err)
	}
	if a.Notice() != noticeNextAI.String() {
		t.Fatalf("notice: %q", a.Notice())
	}
	open = false
	if a.Notice() != "" {
		t.Fatal("the restart notice with NextAI closed")
	}
	open = true
	if runtime.GOOS == "windows" {
		// the Restart is a Mac's: findRestartable matches the bundle's
		// executable by filepath.Join, "\" here (#4115)
		return
	}
	wrote := time.Now().Add(-30 * time.Minute)
	os.Chtimes(path, wrote, wrote)
	if a.AppBehind() == nil {
		t.Fatal("no Restart for NextAI started before magpie wrote its settings")
	}
	// restarted since magpie's write
	start = time.Now().Add(-10 * time.Second)
	if a.AppBehind() != nil {
		t.Fatal("a Restart for NextAI started after magpie's write")
	}
}
