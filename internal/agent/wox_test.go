package agent

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// woxUser is the AIProviders value of a Wox whose user added OpenAI and
// Ollama in its Settings › AI, as json.Marshal of []setting.AIProvider
// writes it (ReasoningEffort and Executable left out when empty).
const woxUser = `[{"Name":"openai","Alias":"","ApiKey":"sk-user","Host":""},{"Name":"ollama","Alias":"home","ApiKey":"","Host":"http://localhost:11434","ReasoningEffort":"high"}]`

// woxMake makes wox.db in dir as Wox 2.x leaves it: gorm's wox_settings
// table, a hotkey row, and AIProviders holding list ("" for no row).
func woxMake(t *testing.T, dir, list string) string {
	t.Helper()
	os.MkdirAll(dir, 0o755)
	path := filepath.Join(dir, "wox.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, q := range []string{
		"CREATE TABLE `wox_settings` (`key` text,`value` text,PRIMARY KEY (`key`))",
		"CREATE TABLE `oplogs` (`id` text,`entity_type` text,`entity_id` text,`operation` text,`key` text,`value` text,`timestamp` integer,`sync_status` text,PRIMARY KEY (`id`))",
		`INSERT INTO wox_settings (key, value) VALUES ('MainHotkey', '"alt+space"')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	if list != "" {
		if _, err := db.Exec(`INSERT INTO wox_settings (key, value) VALUES ('AIProviders', ?)`, list); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

// woxRows is every row of wox_settings and oplogs, as text.
func woxRows(t *testing.T, path string) string {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var b strings.Builder
	for _, q := range []string{`SELECT key, value FROM wox_settings ORDER BY key`, `SELECT id, key FROM oplogs ORDER BY id`} {
		rows, err := db.Query(q)
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var k, v string
			rows.Scan(&k, &v)
			b.WriteString(k + "=" + v + "\n")
		}
		rows.Close()
	}
	return b.String()
}

func woxList(t *testing.T, path string) string {
	t.Helper()
	list, ok := woxRead(path)
	if !ok {
		t.Fatalf("%s unreadable", path)
	}
	return list
}

// Wox (asked for on X): Connect adds Wox's own magpie provider at the
// gateway with the key naming Wox, beside the user's providers kept byte
// for byte; a sync with nothing new writes nothing; Disconnect takes it
// out and the row with it when it was all there was.
func TestWoxProvider(t *testing.T) {
	home := syncHome(t)
	if err := provider.Save(provider.Provider{ID: "deepseek", Name: "DeepSeek", Chat: "https://api.deepseek.com/v1", Key: "k", Models: []string{"pro"}}); err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(All(), func(x *Agent) bool {
		return x.ID == "wox" && x.Name == "Wox" && x.Icon == "wox" && x.ListsModels
	}) {
		t.Fatal("Wox is not among the agents")
	}
	if got := usage.AgentOf("Wox"); got != "wox" {
		t.Fatalf("Wox's User-Agent read as %q", got)
	}
	a := wox(home)
	dir := filepath.Join(home, ".wox", "wox-user")
	if a.Path != filepath.Join(dir, "wox.db") {
		t.Fatalf("path %s", a.Path)
	}
	f := a.Field("provider")
	if err := f.Set(magpieID); !errors.Is(err, errWoxNoDB) {
		t.Fatalf("set before Wox's first start: %v", err)
	}
	if _, err := os.Stat(a.Path); err == nil {
		t.Fatal("magpie made wox.db")
	}
	path := woxMake(t, dir, woxUser)
	if !a.Detected() {
		t.Fatal("Wox not found by its wox.db")
	}
	if f.Get() != "" {
		t.Fatal("connected before Connect")
	}
	before := woxRows(t, path)
	if err := f.Set(magpieID); err != nil {
		t.Fatal(err)
	}
	gw := gateway.URL()
	list := woxList(t, path)
	if !strings.HasPrefix(list, strings.TrimSuffix(woxUser, "]")+",") {
		t.Fatalf("the user's providers changed:\n%s", list)
	}
	m := gjson.Get(list, "2")
	if m.Get("Name").String() != "magpie" || m.Get("Alias").String() != "" || m.Get("Host").String() != strings.TrimRight(gw, "/")+"/v1" || m.Get("ApiKey").String() != agentKeyAt("wox", gw) {
		t.Fatalf("magpie's provider: %s", m.Raw)
	}
	if f.Get() != magpieID {
		t.Fatal("not connected after Connect")
	}
	after := woxRows(t, path)
	if strings.Replace(after, "AIProviders="+list+"\n", "AIProviders="+woxUser+"\n", 1) != before {
		t.Fatalf("another row moved:\n%s\nwas\n%s", after, before)
	}

	// a sync with nothing new writes nothing
	stamp := time.Now().Add(-time.Hour)
	os.Chtimes(path, stamp, stamp)
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(path); !fi.ModTime().Equal(stamp) {
		t.Fatal("a sync with nothing new wrote wox.db")
	}
	if woxList(t, path) != list {
		t.Fatal("a sync changed the list")
	}

	if err := a.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if got := woxList(t, path); got != woxUser {
		t.Fatalf("after Disconnect:\n%s\nwant\n%s", got, woxUser)
	}
	if f.Get() != "" {
		t.Fatal("connected after Disconnect")
	}

	// a Wox with no providers: the row magpie made goes with Disconnect
	os.Remove(path)
	path = woxMake(t, dir, "")
	if err := f.Set(magpieID); err != nil {
		t.Fatal(err)
	}
	if got := woxList(t, path); gjson.Get(got, "#").Int() != 1 || gjson.Get(got, "0.Name").String() != "magpie" {
		t.Fatalf("no providers before: %s", got)
	}
	if err := f.Set(""); err != nil {
		t.Fatal(err)
	}
	if got := woxRows(t, path); got != "MainHotkey=\"alt+space\"\n" {
		t.Fatalf("after Disconnect: %q", got)
	}
}

// A magpie provider the user added in Wox themselves: one pointing at the
// gateway already is magpie connected, and Connect leaves it as it is; one
// pointing elsewhere is written over with its other fields kept, and
// Disconnect gives it back as it was.
func TestWoxUsersOwnMagpie(t *testing.T) {
	home := syncHome(t)
	dir := filepath.Join(home, ".wox", "wox-user")
	a := wox(home)
	f := a.Field("provider")

	// Wox's blank Host and key are its defaults, magpie's own
	if gateway.URL() == "http://127.0.0.1:3425" {
		path := woxMake(t, dir, `[{"Name":"magpie","Alias":"","ApiKey":"","Host":""}]`)
		if f.Get() != magpieID {
			t.Fatal("Wox's default magpie provider not read as connected")
		}
		if err := f.Set(magpieID); err != nil {
			t.Fatal(err)
		}
		if got := woxList(t, path); got != `[{"Name":"magpie","Alias":"","ApiKey":"","Host":""}]` {
			t.Fatalf("Connect wrote over Wox's defaults: %s", got)
		}
		os.Remove(path)
	}

	theirs := `[{"Name":"magpie","Alias":"","ApiKey":"theirs","Host":"http://10.0.0.2:3425/v1","ReasoningEffort":"low"},{"Name":"magpie","Alias":"lan","ApiKey":"x","Host":"http://10.0.0.3:3425/v1"}]`
	path := woxMake(t, dir, theirs)
	if f.Get() != "" {
		t.Fatal("a magpie provider elsewhere read as connected")
	}
	if err := f.Set(magpieID); err != nil {
		t.Fatal(err)
	}
	list := woxList(t, path)
	gw := gateway.URL()
	if m := gjson.Get(list, "0"); m.Get("Host").String() != strings.TrimRight(gw, "/")+"/v1" || m.Get("ApiKey").String() != agentKeyAt("wox", gw) || m.Get("ReasoningEffort").String() != "low" {
		t.Fatalf("magpie's provider: %s", m.Raw)
	}
	if gjson.Get(list, "1").Raw != `{"Name":"magpie","Alias":"lan","ApiKey":"x","Host":"http://10.0.0.3:3425/v1"}` || gjson.Get(list, "#").Int() != 2 {
		t.Fatalf("the aliased provider moved: %s", list)
	}
	// a second Connect doesn't keep magpie's own write as the user's
	if err := f.Set(magpieID); err != nil {
		t.Fatal(err)
	}
	if err := f.Set(""); err != nil {
		t.Fatal(err)
	}
	if got := woxList(t, path); got != theirs {
		t.Fatalf("after Disconnect:\n%s\nwant\n%s", got, theirs)
	}
}

// A value or a database Wox wouldn't read as its providers is left alone.
func TestWoxUnknownIsLeftAlone(t *testing.T) {
	home := syncHome(t)
	dir := filepath.Join(home, ".wox", "wox-user")
	a := wox(home)
	for _, v := range []string{`{"Name":"magpie"}`, `["x"]`, `[{"Name":"a"},3]`, `not json`} {
		path := woxMake(t, dir, v)
		if err := a.Field("provider").Set(magpieID); !errors.Is(err, errWoxUnknown) {
			t.Fatalf("%s: %v", v, err)
		}
		if got := woxList(t, path); got != v {
			t.Fatalf("%s written: %s", v, got)
		}
		os.Remove(path)
	}
	os.MkdirAll(dir, 0o755)
	db, err := sql.Open("sqlite", filepath.Join(dir, "wox.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE other (k text)`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if err := a.Field("provider").Set(magpieID); !errors.Is(err, errWoxUnknown) {
		t.Fatalf("no wox_settings: %v", err)
	}
}

// The user data folder Wox was moved to (~/.wox/.userdata.location, as
// its Settings › Data write it; a leading ~ is home) is where magpie
// writes.
func TestWoxFoundWhereTheUserPutIt(t *testing.T) {
	home := syncHome(t)
	moved := filepath.Join(home, "Dropbox", "wox")
	os.MkdirAll(filepath.Join(home, ".wox"), 0o755)
	for _, loc := range []string{moved, moved + "\n", "~/Dropbox/wox"} {
		os.WriteFile(filepath.Join(home, ".wox", ".userdata.location"), []byte(loc), 0o644)
		if got := woxDB(home); got != filepath.Join(moved, "wox.db") {
			t.Fatalf("%q: %s", loc, got)
		}
	}
	path := woxMake(t, moved, woxUser)
	a := wox(home)
	if err := a.Field("provider").Set(magpieID); err != nil {
		t.Fatal(err)
	}
	if gjson.Get(woxList(t, path), "#").Int() != 3 {
		t.Fatal("magpie's provider not in the moved folder")
	}
	if _, err := os.Stat(filepath.Join(home, ".wox", "wox-user", "wox.db")); err == nil {
		t.Fatal("magpie wrote in the default folder")
	}
	os.WriteFile(filepath.Join(home, ".wox", ".userdata.location"), []byte(""), 0o644)
	if got := woxDB(home); got != filepath.Join(home, ".wox", "wox-user", "wox.db") {
		t.Fatalf("an empty location: %s", got)
	}
}

// A running Wox holds the providers it read at start: the row says to
// restart it, and on a Mac offers a Restart once magpie's provider changed
// since it started; Wox's own writes to wox.db aren't such a change.
func TestWoxRestart(t *testing.T) {
	home := restartSandbox(t)
	dir := filepath.Join(home, ".wox", "wox-user")
	path := woxMake(t, dir, woxUser)
	apps := filepath.Join(home, "Applications")
	bundle := macApp(t, apps, "Wox.app", "com.github.wox", "wox")
	restartOnMac = true
	appFolders = func() []string { return []string{apps} }
	start := time.Now().Add(-time.Hour)
	exe := filepath.Join(bundle, "Contents", "MacOS", "wox")
	running = func(pat string) []runningProc {
		if regexp.MustCompile(pat).MatchString(exe) {
			return []runningProc{{time.Since(start), exe}}
		}
		return nil
	}
	open := true
	wasRunning := Running
	Running = func(pats ...string) bool {
		for _, p := range pats {
			if open && regexp.MustCompile(p).MatchString(bundle+"/Contents/MacOS/wox") {
				return true
			}
		}
		return false
	}
	t.Cleanup(func() { Running = wasRunning })
	for _, cmd := range []string{"/usr/bin/wox", bundle + "/Contents/MacOS/wox", "/tmp/.mount_WoxAbc/usr/bin/wox --flag"} {
		if !slices.ContainsFunc(woxProc, func(p string) bool { return regexp.MustCompile(p).MatchString(cmd) }) {
			t.Fatalf("%s doesn't read as Wox", cmd)
		}
	}
	for _, cmd := range []string{"/usr/bin/woxi", "/Applications/Wox.app/Contents/MacOS/wox-ui", "/Users/u/.wox/wox-user/plugins/x/run"} {
		if slices.ContainsFunc(woxProc, func(p string) bool { return regexp.MustCompile(p).MatchString(cmd) }) {
			t.Fatalf("%s reads as Wox", cmd)
		}
	}

	a := wox(home)
	if a.AppBehind() != nil || a.Notice() != "" {
		t.Fatal("a Restart or notice before magpie changed anything")
	}
	if err := a.Field("provider").Set(magpieID); err != nil {
		t.Fatal(err)
	}
	if a.Notice() != noticeWox.String() {
		t.Fatalf("notice: %q", a.Notice())
	}
	open = false
	if a.Notice() != "" {
		t.Fatal("the restart notice with Wox closed")
	}
	open = true
	wrote := time.Now().Add(-30 * time.Minute)
	os.Chtimes(path, wrote, wrote)
	if a.AppBehind() == nil {
		t.Fatal("no Restart for Wox started before magpie wrote its provider")
	}

	// restarted, then Wox writes a setting of its own
	start = time.Now().Add(-10 * time.Second)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE wox_settings SET value = '"cmd+space"' WHERE key = 'MainHotkey'`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if got := a.AppBehind(); got != nil {
		t.Fatalf("Wox's own write read as magpie's change: behind since %v", got.Since)
	}
	if err := a.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if a.AppBehind() == nil {
		t.Fatal("no Restart after magpie took its provider out")
	}
	if r := restartApps["wox"]; r.mac.id != "com.github.wox" {
		t.Fatalf("restartable: %+v", r)
	}
}
