package agent

import (
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
)

// copilotAppSchemaSQL is the tables of ~/.copilot/data.db magpie writes,
// as GitHub Copilot 1.6.2 made them.
//
//go:embed testdata/copilotapp/schema.sql
var copilotAppSchemaSQL string

// copilotAppUser is the id of the provider the user added in GitHub
// Copilot's Settings, as the app names one: a UUID.
const copilotAppUser = "95a2420e-6c1f-4f5e-9d4b-0d5c6e1f2a3b"

// copilotAppMake makes data.db in dir as GitHub Copilot leaves it: WAL,
// its tables, a signed-in account and a provider of the user's own with a
// model, both as the app's Settings wrote them.
func copilotAppMake(t *testing.T, dir string) {
	t.Helper()
	os.MkdirAll(dir, 0o755)
	db, err := sql.Open("sqlite", filepath.Join(dir, "data.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, q := range []string{`PRAGMA journal_mode = WAL`, copilotAppSchemaSQL,
		`INSERT INTO accounts (id, login) VALUES ('acc-1', 'octocat')`,
		`INSERT INTO model_providers (id, name, type, settings_json) VALUES ('` + copilotAppUser + `', 'x2', 'custom', '{"baseUrl":"http://127.0.0.1:3425/v1","wireApi":"completions","authKind":"none","headersJson":"{\"Authorization\":\"Bearer t\"}"}')`,
		`INSERT INTO provider_models (id, provider_id, model_id, display_name, supported_reasoning_efforts) VALUES ('3d0c7e9a-1b2c-4d5e-8f90-a1b2c3d4e5f6', '` + copilotAppUser + `', 'm1', 'M1', '["low","medium","high","xhigh"]')`,
		`INSERT INTO sessions (id, title, provider_id) VALUES ('s-user', 'theirs', '` + copilotAppUser + `')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%.60s: %v", q, err)
		}
	}
}

func copilotAppDB(t *testing.T, dir string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(dir, "data.db")+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func copilotAppExec(t *testing.T, dir, q string, args ...any) {
	t.Helper()
	db := copilotAppDB(t, dir)
	if _, err := db.Exec(q, args...); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	db.Close()
}

// copilotAppDump is every row of the tables magpie may write, as text:
// what a check that nothing else moved compares.
func copilotAppDump(t *testing.T, dir, where string) string {
	t.Helper()
	db := copilotAppDB(t, dir)
	defer db.Close()
	var b strings.Builder
	for _, q := range []string{
		`SELECT * FROM model_providers WHERE ` + where + ` ORDER BY id`,
		`SELECT * FROM provider_models WHERE ` + strings.ReplaceAll(where, "id", "provider_id") + ` ORDER BY id`,
		`SELECT id, coalesce(provider_id, '') FROM sessions ORDER BY id`,
	} {
		rows, err := db.Query(q)
		if err != nil {
			t.Fatal(err)
		}
		cols, _ := rows.Columns()
		for rows.Next() {
			v := make([]any, len(cols))
			p := make([]any, len(cols))
			for i := range v {
				p[i] = &v[i]
			}
			rows.Scan(p...)
			for _, x := range v {
				if bs, ok := x.([]byte); ok {
					x = string(bs)
				} else if x == nil {
					x = ""
				}
				fmt.Fprint(&b, x, "|")
			}
			b.WriteByte('\n')
		}
		rows.Close()
	}
	return b.String()
}

// copilotAppModelRow is a row of provider_models as GitHub Copilot's
// list reads it.
type copilotAppModelRow struct {
	ID, ModelID, Name string
	Prompt, Out       sql.NullInt64
	Efforts           sql.NullString
	Vision            int
}

func copilotAppModels(t *testing.T, dir, providerID string) []copilotAppModelRow {
	t.Helper()
	db := copilotAppDB(t, dir)
	defer db.Close()
	rows, err := db.Query(`SELECT id, model_id, display_name, max_prompt_tokens, max_output_tokens, supported_reasoning_efforts, supports_vision FROM provider_models WHERE provider_id = ? ORDER BY id`, providerID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []copilotAppModelRow
	for rows.Next() {
		var r copilotAppModelRow
		if err := rows.Scan(&r.ID, &r.ModelID, &r.Name, &r.Prompt, &r.Out, &r.Efforts, &r.Vision); err != nil {
			t.Fatal(err)
		}
		out = append(out, r)
	}
	return out
}

// copilotAppSettingsAt is the settings of the provider id, with its
// headers read out of their string as the app reads them.
func copilotAppSettingsAt(t *testing.T, dir, id string) (name string, settings map[string]any, headers map[string]string) {
	t.Helper()
	db := copilotAppDB(t, dir)
	defer db.Close()
	var raw, typ string
	var account sql.NullString
	if err := db.QueryRow(`SELECT name, type, settings_json, account_id FROM model_providers WHERE id = ?`, id).Scan(&name, &typ, &raw, &account); err != nil {
		t.Fatalf("%s: %v", id, err)
	}
	if typ != "custom" || account.Valid {
		t.Fatalf("%s: type %q account %v", id, typ, account)
	}
	if err := json.Unmarshal([]byte(raw), &settings); err != nil {
		t.Fatalf("settings_json GitHub Copilot can't read: %v\n%s", err, raw)
	}
	h, ok := settings["headersJson"].(string)
	if !ok {
		t.Fatalf("headersJson isn't a string: %s", raw)
	}
	if err := json.Unmarshal([]byte(h), &headers); err != nil {
		t.Fatalf("headersJson GitHub Copilot can't read: %v\n%s", err, raw)
	}
	return name, settings, headers
}

func copilotAppCount(t *testing.T, dir, q string, args ...any) int {
	t.Helper()
	db := copilotAppDB(t, dir)
	defer db.Close()
	var n int
	if err := db.QueryRow(q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// copilotAppLinux installs GitHub Copilot's deb under a root of the
// test's, or takes it away.
func copilotAppLinux(t *testing.T, root string, on bool) {
	t.Helper()
	if !on {
		os.RemoveAll(filepath.Join(root, "usr"))
		return
	}
	os.MkdirAll(filepath.Join(root, "usr", "bin"), 0o755)
	os.MkdirAll(filepath.Join(root, "usr", "lib", "GitHub Copilot", "icons"), 0o755)
	os.WriteFile(filepath.Join(root, "usr", "bin", "github"), []byte("\x7fELF"), 0o755)
}

// GitHub Copilot's app (ailinician on Discord): connecting it puts one
// provider of magpie's in data.db, as the app's own Settings writes a
// custom one, with magpie's models as its models. A sync keeps what the
// user changed in it and writes nothing when nothing changed; the user's
// own providers and models are never touched; Disconnect takes out
// magpie's row and its models and nothing else.
func TestCopilotAppProvider(t *testing.T) {
	home := syncHome(t)
	t.Setenv("COPILOT_HOME", "")
	root := t.TempDir()
	wasOS, wasRoot := copilotAppOS, copilotAppRoot
	copilotAppOS, copilotAppRoot = "linux", root
	t.Cleanup(func() { copilotAppOS, copilotAppRoot = wasOS, wasRoot })
	if err := provider.Save(provider.Provider{ID: "deepseek", Name: "DeepSeek", Chat: "https://api.deepseek.com/v1", Key: "k", Models: []string{"pro", "flash"}}); err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(All(), func(x *Agent) bool {
		return x.ID == "copilot-app" && x.Name == "GitHub Copilot" && x.Icon == "copilot-app" && x.ListsModels
	}) {
		t.Fatal("GitHub Copilot is not among the agents")
	}
	a := copilotApp(home)
	dir := filepath.Join(home, ".copilot")
	if a.Path != filepath.Join(dir, "data.db") {
		t.Fatalf("path %s", a.Path)
	}
	// Copilot CLI's folder is no sign of the app
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{}`), 0o600)
	if a.Detected() {
		t.Fatal("found with only Copilot CLI's folder")
	}
	f := a.Field("provider")
	if err := f.Set(magpieID); !errors.Is(err, errCopilotAppNoDB) {
		t.Fatalf("set before GitHub Copilot's first start: %v", err)
	}
	if _, err := os.Stat(a.Path); err == nil {
		t.Fatal("magpie made data.db")
	}
	copilotAppMake(t, dir)
	if a.Detected() {
		t.Fatal("found with no app installed and no row of magpie's")
	}
	// another program's /usr/bin/github alone isn't the app
	os.MkdirAll(filepath.Join(root, "usr", "bin"), 0o755)
	os.WriteFile(filepath.Join(root, "usr", "bin", "github"), []byte("#!/bin/sh"), 0o755)
	if a.Detected() {
		t.Fatal("another /usr/bin/github read as GitHub Copilot")
	}
	copilotAppLinux(t, root, true)
	if !a.Detected() {
		t.Fatal("not found with its deb installed")
	}
	if f.Get() != "" || a.Notice() != "" {
		t.Fatalf("get %q, notice %q before connecting", f.Get(), a.Notice())
	}
	user := copilotAppDump(t, dir, "id <> 'magpie'")
	if err := f.Set(magpieID); err != nil {
		t.Fatal(err)
	}
	if f.Get() != magpieID || !a.Wired() {
		t.Fatalf("get after set: %q", f.Get())
	}

	gw := gateway.URL()
	name, settings, headers := copilotAppSettingsAt(t, dir, copilotAppRow)
	if name != "magpie" || settings["baseUrl"] != gw+"/v1" || settings["wireApi"] != "completions" || settings["authKind"] != "none" {
		t.Fatalf("row %q %v", name, settings)
	}
	if headers["Authorization"] != "Bearer "+agentKeyAt("copilot-app", gw) || len(headers) != 1 {
		t.Fatalf("headers %v", headers)
	}
	want := copilotAppWant(gw)
	ms := copilotAppModels(t, dir, copilotAppRow)
	var ids []string
	for _, m := range ms {
		ids = append(ids, m.ModelID)
		if m.ID != copilotAppModel+m.ModelID || m.Name == "" {
			t.Errorf("model %+v", m)
		}
		i := slices.IndexFunc(want.Models, func(w copilotAppWantModel) bool { return w.ModelID == m.ModelID })
		if i < 0 {
			t.Errorf("%s isn't magpie's", m.ModelID)
			continue
		}
		w := want.Models[i]
		if m.Name != w.Name || m.Prompt != w.Prompt || m.Out != w.Out || m.Efforts != w.Efforts || m.Vision != w.Vision {
			t.Errorf("model %+v, want %+v", m, w)
		}
		if m.Efforts.Valid {
			var l []string
			if json.Unmarshal([]byte(m.Efforts.String), &l) != nil || len(l) == 0 || slices.ContainsFunc(l, func(e string) bool { return !slices.Contains(copilotLevels, e) }) {
				t.Errorf("%s's efforts %q aren't GitHub Copilot's", m.ModelID, m.Efforts.String)
			}
		}
	}
	if !slices.Contains(ids, "deepseek/pro") || !slices.Contains(ids, "deepseek/flash") {
		t.Fatalf("models %v", ids)
	}
	if got := copilotAppDump(t, dir, "id <> 'magpie'"); got != user {
		t.Fatalf("the user's own rows changed:\n%s\nwas\n%s", got, user)
	}

	// the user renames it, adds a header and a setting of the app's,
	// takes magpie's pro out and adds pro of their own in its place, and
	// a chat runs on it
	copilotAppExec(t, dir, `UPDATE model_providers SET name = 'My magpie', settings_json = json_set(settings_json, '$.headersJson', '{"authorization":"Bearer old","X-Team":"a"}', '$.timeoutMs', 9000) WHERE id = 'magpie'`)
	copilotAppExec(t, dir, `DELETE FROM provider_models WHERE id = 'magpie:deepseek/pro'`)
	copilotAppExec(t, dir, `INSERT INTO provider_models (id, provider_id, model_id, display_name) VALUES ('7f1e2d3c-0000-4000-8000-000000000002', 'magpie', 'deepseek/pro', 'My pro')`)
	copilotAppExec(t, dir, `INSERT INTO sessions (id, title, provider_id) VALUES ('s-magpie', 'ours', 'magpie')`)
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	name, settings, headers = copilotAppSettingsAt(t, dir, copilotAppRow)
	if name != "My magpie" || settings["timeoutMs"] != float64(9000) || headers["X-Team"] != "a" {
		t.Fatalf("what the user set went: %q %v %v", name, settings, headers)
	}
	if headers["Authorization"] != "Bearer "+agentKeyAt("copilot-app", gw) || len(headers) != 2 {
		t.Fatalf("headers %v", headers)
	}
	ms = copilotAppModels(t, dir, copilotAppRow)
	if !slices.ContainsFunc(ms, func(m copilotAppModelRow) bool {
		return m.ID == "7f1e2d3c-0000-4000-8000-000000000002" && m.Name == "My pro"
	}) ||
		slices.ContainsFunc(ms, func(m copilotAppModelRow) bool { return m.ID == "magpie:deepseek/pro" }) {
		t.Fatalf("the user's own pro: %+v", ms)
	}

	// nothing new: nothing written
	copilotAppExec(t, dir, `UPDATE model_providers SET updated_at = 'then' WHERE id = 'magpie'`)
	copilotAppExec(t, dir, `UPDATE provider_models SET updated_at = 'then' WHERE provider_id = 'magpie'`)
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if n := copilotAppCount(t, dir, `SELECT count(*) FROM provider_models WHERE provider_id = 'magpie' AND updated_at <> 'then'`) +
		copilotAppCount(t, dir, `SELECT count(*) FROM model_providers WHERE id = 'magpie' AND updated_at <> 'then'`); n != 0 {
		t.Fatalf("a sync with nothing new wrote %d rows", n)
	}

	// a model gone from magpie leaves the list; the gateway's port moves
	if err := provider.Save(provider.Provider{ID: "deepseek", Name: "DeepSeek", Chat: "https://api.deepseek.com/v1", Key: "k", Models: []string{"pro"}}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MAGPIE_ADDR", "127.0.0.1:3499")
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if copilotAppCount(t, dir, `SELECT count(*) FROM provider_models WHERE id = 'magpie:deepseek/flash'`) != 0 {
		t.Fatal("a model magpie no longer has stayed")
	}
	if _, settings, _ = copilotAppSettingsAt(t, dir, copilotAppRow); settings["baseUrl"] != "http://127.0.0.1:3499/v1" {
		t.Fatalf("baseUrl after the port moved: %v", settings["baseUrl"])
	}
	if got := copilotAppDump(t, dir, "id <> 'magpie'"); got != strings.Replace(user, "s-user|", "s-magpie|magpie|\ns-user|", 1) {
		t.Fatalf("the user's own rows changed:\n%s\nwas\n%s", got, user)
	}

	// turned off: magpie's row and its models go, the chat on it is left
	// with no provider, and the user's are as they were
	if err := f.Set(""); err != nil {
		t.Fatal(err)
	}
	if f.Get() != "" || a.Wired() {
		t.Fatal("still wired after turning it off")
	}
	if copilotAppCount(t, dir, `SELECT count(*) FROM model_providers WHERE id = 'magpie'`)+copilotAppCount(t, dir, `SELECT count(*) FROM provider_models WHERE provider_id = 'magpie'`) != 0 {
		t.Fatal("magpie's row or models stayed")
	}
	if copilotAppCount(t, dir, `SELECT count(*) FROM sessions WHERE id = 's-magpie' AND provider_id IS NULL`) != 1 {
		t.Fatal("the chat on magpie's row still points at it")
	}
	if got := copilotAppDump(t, dir, "1"); got != strings.Replace(user, "s-user|", "s-magpie||\ns-user|", 1) {
		t.Fatalf("after Disconnect:\n%s\nwant\n%s", got, user)
	}
	if err := f.Set(""); err != nil {
		t.Fatalf("turning it off again: %v", err)
	}
	// no app and no row: not listed
	copilotAppLinux(t, root, false)
	if a.Detected() {
		t.Fatal("found with the app gone and no row of magpie's")
	}
}

// What magpie can't read as GitHub Copilot writes it is left alone, byte
// for byte: a row of magpie's id an account owns, settings or headers
// that aren't the objects the app writes, and tables without a column
// magpie writes.
func TestCopilotAppUnknownIsLeftAlone(t *testing.T) {
	home := syncHome(t)
	t.Setenv("COPILOT_HOME", filepath.Join(home, "ch"))
	dir := filepath.Join(home, "ch")
	a := copilotApp(home)
	if a.Path != filepath.Join(dir, "data.db") {
		t.Fatalf("COPILOT_HOME not followed: %s", a.Path)
	}
	for _, c := range []struct {
		name, q string
		want    error
	}{
		{"an account's row", `INSERT INTO model_providers (id, name, type, settings_json, account_id) VALUES ('magpie', 'magpie', 'custom', '{}', 'acc-1')`, errCopilotAppAccount},
		{"settings not an object", `INSERT INTO model_providers (id, name, type, settings_json) VALUES ('magpie', 'magpie', 'custom', '[1]')`, errCopilotAppUnknown},
		{"settings not JSON", `INSERT INTO model_providers (id, name, type, settings_json) VALUES ('magpie', 'magpie', 'custom', '{baseUrl')`, errCopilotAppUnknown},
		{"headers not a string", `INSERT INTO model_providers (id, name, type, settings_json) VALUES ('magpie', 'magpie', 'custom', '{"headersJson":{"a":"b"}}')`, errCopilotAppUnknown},
		{"headers not an object", `INSERT INTO model_providers (id, name, type, settings_json) VALUES ('magpie', 'magpie', 'custom', '{"headersJson":"[1]"}')`, errCopilotAppUnknown},
		{"a column gone", `ALTER TABLE provider_models DROP COLUMN supported_reasoning_efforts`, errCopilotAppUnknown},
	} {
		os.RemoveAll(dir)
		copilotAppMake(t, dir)
		copilotAppExec(t, dir, c.q)
		was := copilotAppDump(t, dir, "1")
		if err := a.Field("provider").Set(magpieID); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", c.name, err, c.want)
		}
		if err := a.Sync(); err != nil && !errors.Is(err, c.want) {
			t.Errorf("%s: sync %v", c.name, err)
		}
		if c.want == errCopilotAppAccount {
			if a.Field("provider").Get() != "" {
				t.Errorf("%s: an account's row read as magpie's", c.name)
			}
			if err := a.Field("provider").Set(""); !errors.Is(err, c.want) {
				t.Errorf("%s: turning off: %v", c.name, err)
			}
		}
		if got := copilotAppDump(t, dir, "1"); got != was {
			t.Errorf("%s: changed:\n%s\nwas\n%s", c.name, got, was)
		}
	}
}

// GitHub Copilot is found where each system's installer puts it, and not
// for Copilot CLI's folder or GitHub Desktop.
func TestCopilotAppInstalledPerSystem(t *testing.T) {
	home := syncHome(t)
	wasOS, wasRoot, wasFolders := copilotAppOS, copilotAppRoot, appFolders
	t.Cleanup(func() { copilotAppOS, copilotAppRoot, appFolders = wasOS, wasRoot, wasFolders })
	put := func(p string) {
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("x"), 0o755)
	}

	copilotAppOS = "windows"
	local, pf := filepath.Join(home, "AppData", "Local"), filepath.Join(home, "Program Files")
	t.Setenv("ProgramFiles", pf)
	t.Setenv("ProgramW6432", pf)
	put(filepath.Join(local, "GitHubDesktop", "GitHubDesktop.exe"))
	put(filepath.Join(local, "Programs", "GitHub Copilot", "uninstall.exe"))
	if copilotAppInstalled() {
		t.Fatal("found on Windows with no github.exe")
	}
	put(filepath.Join(local, "Programs", "GitHub Copilot", "github.exe"))
	if !copilotAppInstalled() {
		t.Fatal("the per-user install not found")
	}
	os.RemoveAll(filepath.Join(local, "Programs"))
	put(filepath.Join(pf, "GitHub Copilot", "github.exe"))
	if !copilotAppInstalled() {
		t.Fatal("the per-machine install not found")
	}

	copilotAppOS = "darwin"
	apps := filepath.Join(home, "Applications")
	appFolders = func() []string { return []string{apps} }
	macApp(t, apps, "GitHub Desktop.app", "com.github.GitHubClient", "GitHub Desktop")
	if copilotAppInstalled() {
		t.Fatal("GitHub Desktop read as GitHub Copilot")
	}
	macApp(t, apps, "GitHub Copilot.app", "com.github.githubapp", "github")
	if !copilotAppInstalled() {
		t.Fatal("GitHub Copilot.app not found")
	}

	copilotAppOS = "linux"
	copilotAppRoot = t.TempDir()
	if copilotAppInstalled() {
		t.Fatal("found on Linux with nothing installed")
	}
	copilotAppLinux(t, copilotAppRoot, true)
	if !copilotAppInstalled() {
		t.Fatal("the deb's install not found")
	}
}

// GitHub Copilot's row offers a Restart while the app runs on a data.db
// older than magpie's change to its row; the app's own writes and a sync
// with nothing new don't. The process patterns are the app's, never
// Copilot CLI's or GitHub Desktop's.
func TestCopilotAppRestart(t *testing.T) {
	home := restartSandbox(t)
	t.Setenv("COPILOT_HOME", "")
	dir := filepath.Join(home, ".copilot")
	copilotAppMake(t, dir)
	apps := filepath.Join(home, "Applications")
	bundle := macApp(t, apps, "GitHub Copilot.app", "com.github.githubapp", "github")
	restartOnMac = true
	appFolders = func() []string { return []string{apps} }
	start := time.Now().Add(-time.Hour)
	// the bundle's program as the restart code names it, in this system's
	// separators (a Mac's own on a Mac)
	exe := filepath.Join(bundle, "Contents", "MacOS", "github")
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
			if open && regexp.MustCompile(p).MatchString(bundle+"/Contents/MacOS/github") {
				return true
			}
		}
		return false
	}
	t.Cleanup(func() { Running = wasRunning })
	for _, cmd := range []string{
		"/opt/homebrew/bin/node /opt/homebrew/lib/node_modules/@github/copilot/index.js",
		"/Users/u/.local/bin/copilot --resume",
		"/Applications/GitHub Desktop.app/Contents/MacOS/GitHub Desktop",
		"/usr/bin/github-desktop",
		"/usr/lib/GitHub Copilot/copilot-extension-host --stdio",
		`C:\Users\u\AppData\Local\GitHubDesktop\app-3.4.0\GitHubDesktop.exe`,
	} {
		for _, p := range copilotAppProc {
			if regexp.MustCompile(p).MatchString(cmd) {
				t.Fatalf("%s reads as GitHub Copilot", cmd)
			}
		}
	}
	for _, cmd := range []string{bundle + "/Contents/MacOS/github", `C:\Users\u\AppData\Local\Programs\GitHub Copilot\github.exe`, "/usr/bin/github"} {
		if !slices.ContainsFunc(copilotAppProc, func(p string) bool { return regexp.MustCompile(p).MatchString(cmd) }) {
			t.Fatalf("%s doesn't read as GitHub Copilot", cmd)
		}
	}

	a := copilotApp(home)
	if a.AppBehind() != nil || a.Notice() != "" {
		t.Fatal("a Restart or notice before magpie changed anything")
	}
	if err := a.Field("provider").Set(magpieID); err != nil {
		t.Fatal(err)
	}
	if a.Notice() != noticeCopilotApp.String() {
		t.Fatalf("notice: %q", a.Notice())
	}
	open = false
	if a.Notice() != "" {
		t.Fatal("the restart notice with GitHub Copilot closed")
	}
	open = true
	wrote := time.Now().Add(-30 * time.Minute)
	for _, f := range []string{a.Path, a.Path + "-wal"} {
		os.Chtimes(f, wrote, wrote)
	}
	if a.AppBehind() == nil {
		t.Fatal("no Restart for GitHub Copilot started before magpie wrote its row")
	}

	// restarted, then the user renames magpie's row and adds a chat in
	// the app
	start = time.Now().Add(-10 * time.Second)
	copilotAppExec(t, dir, `UPDATE model_providers SET name = 'Mine', updated_at = 'now' WHERE id = 'magpie'`)
	copilotAppExec(t, dir, `INSERT INTO sessions (id, provider_id) VALUES ('s2', 'magpie')`)
	if got := a.AppBehind(); got != nil {
		t.Fatalf("GitHub Copilot's own write read as magpie's change: behind since %v", got.Since)
	}
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if got := a.AppBehind(); got != nil {
		t.Fatalf("a sync with nothing new read as a change: behind since %v", got.Since)
	}
	if err := provider.Save(provider.Provider{ID: "deepseek", Name: "DeepSeek", Chat: "https://api.deepseek.com/v1", Key: "k", Models: []string{"pro", "flash"}}); err != nil {
		t.Fatal(err)
	}
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if a.AppBehind() == nil {
		t.Fatal("no Restart after magpie added a model")
	}

	// restarted a minute after that change, then disconnected in magpie
	past := time.Now().Add(-2 * time.Minute)
	for _, f := range []string{a.Path, a.Path + "-wal"} {
		os.Chtimes(f, past, past)
	}
	forget("copilot-app.started")
	start = time.Now().Add(-time.Minute)
	if a.AppBehind() != nil {
		t.Fatal("a Restart for a GitHub Copilot started since")
	}
	if err := a.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if a.AppBehind() == nil {
		t.Fatal("no Restart after magpie took its row out")
	}
	r := restartApps["copilot-app"]
	if r.mac.id != "com.github.githubapp" || r.winExe != "github.exe" || r.win == nil {
		t.Fatalf("restartable: %+v", r)
	}
	for image, want := range map[string]bool{
		`C:\Users\u\AppData\Local\Programs\GitHub Copilot\github.exe`:        true,
		`C:\Program Files\GitHub Copilot\github.exe`:                         true,
		`C:\Users\u\AppData\Local\GitHubDesktop\app-3.4.0\GitHubDesktop.exe`: false,
		`C:\tools\github.exe`: false,
	} {
		if r.win(image) != want {
			t.Errorf("%s: restartable %v", image, !want)
		}
	}
}

// GitHub Copilot installed on Windows to a folder the user picked, on
// another drive (ailinician on Discord, v0.1.5793: "not detected"), is
// found from the entry its installer wrote in the list of installed
// programs, as the Windows box's 1.6.2 has it, or as the MSI writes one;
// its running github.exe there is offered a Restart. Microsoft's own
// Copilot, GitHub Desktop, an entry whose folder lost github.exe and
// ~/.copilot/data.db alone, which stays after an uninstall, are not it.
func TestCopilotAppFoundWhereTheUserPutIt(t *testing.T) {
	home := restartSandbox(t)
	t.Setenv("COPILOT_HOME", "")
	wasOS, wasPrograms := copilotAppOS, windowsPrograms
	t.Cleanup(func() { copilotAppOS, windowsPrograms = wasOS, wasPrograms })
	copilotAppOS = "windows"
	local, pf := filepath.Join(home, "AppData", "Local"), filepath.Join(home, "Program Files")
	t.Setenv("LOCALAPPDATA", local)
	t.Setenv("ProgramFiles", pf)
	t.Setenv("ProgramW6432", pf)
	put := func(p string) {
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("x"), 0o755)
	}
	var programs []winProgram
	windowsPrograms = func() []winProgram { return programs }

	// what another drive's folder holds, and what else the list has
	picked := filepath.Join(home, "D", "Apps", "Copilot")
	put(filepath.Join(picked, "github.exe"))
	put(filepath.Join(picked, "uninstall.exe"))
	ms := filepath.Join(home, "Program Files (x86)", "Microsoft", "Copilot", "Application")
	put(filepath.Join(ms, "158.0.4370.61", "copilotapp.exe"))
	put(filepath.Join(ms, "github.exe"))
	desktop := filepath.Join(local, "GitHubDesktop")
	put(filepath.Join(desktop, "github.exe"))
	others := []winProgram{
		{Name: "Copilot", Version: "158.0.4370.61", Location: ms, Icon: filepath.Join(ms, "158.0.4370.61", "copilotapp.exe") + ",0"},
		{Name: "GitHub Desktop", Location: desktop, Icon: filepath.Join(desktop, "app.ico")},
		{Name: "GitHub Copilot", Location: `"` + filepath.Join(home, "E", "gone") + `"`},
	}
	copilotAppMake(t, filepath.Join(home, ".copilot"))
	programs = others
	if copilotAppInstalled() || copilotApp(home).Detected() {
		t.Fatal("found with no GitHub Copilot entry of its own: by Microsoft's Copilot, GitHub Desktop, a leftover entry or data.db")
	}

	for name, entry := range map[string]winProgram{
		// the per-user NSIS installer, as the Windows box has it: every
		// path in quotes
		"nsis": {Name: "GitHub Copilot", Version: "1.6.2", Location: `"` + picked + `"`, Icon: `"` + filepath.Join(picked, "github.exe") + `"`, UninstallExec: `"` + filepath.Join(picked, "uninstall.exe") + `"`},
		// the MSI: INSTALLDIR with its trailing separator, its icon in
		// Windows' Installer folder
		"msi": {Name: "GitHub Copilot", Version: "1.6.2", Location: picked + string(filepath.Separator), Icon: `C:\Windows\Installer\{D9D5A972-1CBC-496E-A915-93CFE0C46419}\ProductIcon`, UninstallExec: `MsiExec.exe /X{D9D5A972-1CBC-496E-A915-93CFE0C46419}`},
		// no InstallLocation: the program its icon names
		"icon": {Name: "GitHub Copilot", Icon: filepath.Join(picked, "github.exe") + ",0"},
	} {
		programs = append(slices.Clone(others), entry)
		if !copilotAppInstalled() || !copilotApp(home).Detected() {
			t.Fatalf("%s: GitHub Copilot in %s not found", name, picked)
		}
	}

	// its Restart, with the app running from that folder (as Windows
	// names it) on a data.db older than magpie's row
	programs = append(slices.Clone(others), winProgram{Name: "GitHub Copilot", Location: `"D:\Apps\Copilot"`})
	r := restartApps["copilot-app"]
	for image, want := range map[string]bool{
		`D:\Apps\Copilot\github.exe`:                                      true,
		`d:\apps\copilot\GitHub.exe`:                                      true,
		`D:\Apps\Copilot\resources\github.exe`:                            false,
		`D:\Apps\Other\github.exe`:                                        false,
		`D:\Apps\Copilot\uninstall.exe`:                                   false,
		`C:\Program Files (x86)\Microsoft\Copilot\Application\github.exe`: false,
	} {
		if r.win(image) != want {
			t.Errorf("%s: restartable %v", image, !want)
		}
	}
	restartOnWindows = true
	start := time.Now().Add(-time.Hour)
	winProcs = func(name string) []winProc {
		if !strings.EqualFold(name, "github.exe") {
			return nil
		}
		return []winProc{{pid: 10, parent: 4, image: `D:\Apps\Copilot\github.exe`, start: start}}
	}
	a := copilotApp(home)
	if err := a.Field("provider").Set(magpieID); err != nil {
		t.Fatal(err)
	}
	wrote := time.Now().Add(-30 * time.Minute)
	for _, f := range []string{a.Path, a.Path + "-wal"} {
		os.Chtimes(f, wrote, wrote)
	}
	if a.AppBehind() == nil {
		t.Fatal("no Restart for GitHub Copilot running from the folder the user picked")
	}
}
