package agent

// GitHub Copilot, GitHub's desktop app (WinGet GitHub.CopilotApp, a Tauri
// app: com.github.githubapp; ailinician on Discord), shares ~/.copilot
// ($COPILOT_HOME) with Copilot CLI and keeps the model providers its model
// picker lists in data.db there, a SQLite database in WAL. As 1.6.2 made
// it (user_version 233) and its own upsert_model_provider and
// upsert_provider_model write them, seen on the Windows box:
//
//	model_providers(id TEXT PK, name, type 'custom', settings_json
//	  {"baseUrl","wireApi":"completions","authKind","headersJson"},
//	  account_id NULL for one the user added, created_at/updated_at ISO)
//	provider_models(id TEXT PK, provider_id → model_providers ON DELETE
//	  CASCADE, model_id, wire_model, display_name, max_prompt_tokens,
//	  max_output_tokens, wire_api_override, supported_reasoning_efforts
//	  (a JSON array of none … max), supports_vision 0/1,
//	  UNIQUE(provider_id, model_id))
//
// A key given as apiKey or bearerToken goes to the system's keychain
// (byok:<id>:apiKey), which magpie doesn't write; authKind "none" with an
// Authorization header in headersJson (a string holding a JSON object)
// needs none, and the app sends it with every request, its /models test
// too. Its own ids are UUIDs, so magpie's row is id "magpie", and its
// models are ids "magpie:<model>": a model the user adds to magpie's row
// in the app has a UUID and stays. The backend reads both tables on every
// list, so a row written beside it is listed as one the app's Settings
// added; whether a window already open asks again isn't known, so the
// row's Notice says to restart it, and the Agents row's Restart does
// (apprestart.go). The tables are edited in one immediate transaction that
// waits on the app's own writes; a sync keeps the row's name and every
// setting and header magpie doesn't write. Disconnect deletes the row as
// delete_model_provider does, its models by the table's cascade.

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/sessions"
	_ "github.com/yetone/magpie/internal/sqlitedb"
)

// copilotAppMac is GitHub Copilot's macOS bundle (1.6.2's Info.plist:
// com.github.githubapp, executable github).
var copilotAppMac = desktopApp{id: "com.github.githubapp", names: []string{"GitHub Copilot.app"}}

// copilotAppRow is magpie's row in GitHub Copilot's model_providers, and
// copilotAppModel the start of the id of each of its models.
const (
	copilotAppRow   = magpieID
	copilotAppModel = magpieID + ":"
)

// errCopilotAppNoDB is a change asked for before GitHub Copilot made its
// database.
var errCopilotAppNoDB = errors.New("GitHub Copilot hasn't made its settings yet: open GitHub Copilot once, then try again")

// errCopilotAppAccount is a row of magpie's id one of the app's accounts
// owns.
var errCopilotAppAccount = errors.New("GitHub Copilot's provider \"magpie\" belongs to one of its accounts, so magpie leaves it alone")

// errCopilotAppUnknown is a database or a row magpie can't read as GitHub
// Copilot writes it.
var errCopilotAppUnknown = errors.New("GitHub Copilot's settings aren't laid out as magpie knows them, so magpie leaves them alone")

// copilotAppOS is the system GitHub Copilot's install is looked for on,
// and copilotAppRoot where Linux's / is; tests stand in for both.
var (
	copilotAppOS   = runtime.GOOS
	copilotAppRoot = "/"
)

// copilotAppProc is GitHub Copilot's process: github in the .app, the
// per-user or per-machine github.exe in a folder GitHub Copilot, the deb's
// and rpm's /usr/bin/github. Tauri runs one process; its webview's are
// WebKit's or WebView2's.
var copilotAppProc = []string{`GitHub Copilot\.app/Contents/MacOS/github( |$)`, `\\GitHub Copilot\\github\.exe`, `^/usr/bin/github( |$)`}

var noticeCopilotApp = newNotice("If GitHub Copilot is open, restart it to see magpie's models in its model picker.")

// copilotAppName is the app's name in Windows' list of installed
// programs, for both its installers: the per-user NSIS one's entry
// Uninstall\GitHub Copilot and the MSI's {ProductCode} (1.6.2, WinGet
// GitHub.CopilotApp; the first seen on the Windows box).
const copilotAppName = "GitHub Copilot"

// copilotAppWinDirs are the folders GitHub Copilot's github.exe may be in
// on Windows: the per-user installer's %LOCALAPPDATA%\Programs\GitHub
// Copilot and the MSI's under Program Files by default, and whatever
// folder either recorded in the list of installed programs, which is
// where it is when the user picked another (ailinician on Discord: a
// folder on another drive, "not detected").
func copilotAppWinDirs() []string {
	var dirs []string
	for _, env := range []string{"LOCALAPPDATA", "ProgramFiles", "ProgramW6432"} {
		d := appdir.Getenv(env)
		if d == "" {
			continue
		}
		if env == "LOCALAPPDATA" {
			d = filepath.Join(d, "Programs")
		}
		dirs = append(dirs, filepath.Join(d, "GitHub Copilot"))
	}
	return append(dirs, windowsProgramDirs(copilotAppName)...)
}

// copilotAppWinInstalled says whether image, a running program's path, is
// github.exe in a folder GitHub Copilot's installer recorded. Paths are
// Windows' whatever system the code runs on, so tests run anywhere.
func copilotAppWinInstalled(image string) bool {
	i := strings.LastIndexAny(image, `\/`)
	if i < 0 || !strings.EqualFold(image[i+1:], "github.exe") {
		return false
	}
	dir := strings.TrimRight(image[:i], `\/`)
	return slices.ContainsFunc(windowsProgramDirs(copilotAppName), func(d string) bool {
		return strings.EqualFold(strings.ReplaceAll(d, "/", `\`), strings.ReplaceAll(dir, "/", `\`))
	})
}

// copilotAppInstalled reports whether GitHub Copilot's app is installed:
// its bundle on a Mac; on Windows its github.exe in one of
// copilotAppWinDirs; on Linux the deb's or rpm's /usr/bin/github beside
// /usr/lib/GitHub Copilot, so another program called github isn't it.
// ~/.copilot/data.db, the app's own database, is no sign by itself: it
// stays after the app is uninstalled. Copilot CLI shares the folder but
// doesn't write it (1.0.95 names no data.db).
func copilotAppInstalled() bool {
	switch copilotAppOS {
	case "darwin":
		return macBundle(copilotAppMac)
	case "windows":
		return slices.ContainsFunc(copilotAppWinDirs(), func(d string) bool { return isFile(filepath.Join(d, "github.exe")) })
	case "linux":
		return isFile(filepath.Join(copilotAppRoot, "usr", "bin", "github")) && isDir(filepath.Join(copilotAppRoot, "usr", "lib", "GitHub Copilot"))
	}
	return false
}

func copilotApp(home string) *Agent {
	dir := filepath.Join(home, ".copilot")
	if d := appdir.Getenv("COPILOT_HOME"); d != "" {
		dir = d
	}
	path := filepath.Join(dir, "data.db")
	write := func(on bool) error {
		if !on {
			return copilotAppEdit(path, copilotAppUnwire)
		}
		return copilotAppEdit(path, copilotAppWire(copilotAppWant(gateway.URL())))
	}
	wired := func() bool { return copilotAppWired(path) }
	return &Agent{
		ID: "copilot-app", Name: "GitHub Copilot", Icon: "copilot-app",
		Notice: func() string {
			if wired() && Running(copilotAppProc...) {
				return noticeCopilotApp.String()
			}
			return ""
		},
		// its requests say github-app/<version> (its /models test, 1.6.2)
		UA:  []string{"github-app"},
		Dir: dir, Path: path,
		// Copilot CLI's folder too
		dirShared: true,
		// installed, or holding magpie's row still, which a Disconnect
		// then takes out
		detect: func() bool { return copilotAppInstalled() || wired() },
		Sync: func() error {
			if !wired() {
				return nil
			}
			return write(true)
		},
		ListsModels: true,
		Fields: []Field{{
			Key: "provider", Label: "provider", Wire: true,
			Get: func() string {
				if wired() {
					return magpieID
				}
				return ""
			},
			Set: func(v string) error { return write(v != "") },
			Options: func(map[string]string) []Option {
				return []Option{{Value: magpieID, Label: "magpie", Icon: "magpie", Note: "every magpie model in GitHub Copilot's model picker"}}
			},
		}},
	}
}

// copilotAppWantModel is a model of magpie's row as provider_models holds
// it.
type copilotAppWantModel struct {
	ModelID, Name string
	Prompt, Out   sql.NullInt64
	Efforts       sql.NullString
	Vision        int
}

// copilotAppWanted is magpie's row for a gateway: its address, the
// Authorization header with the key that names GitHub Copilot, and its
// models.
type copilotAppWanted struct {
	BaseURL, Auth string
	Models        []copilotAppWantModel
}

// copilotAppWant is magpie's row for the gateway at gw: Chat Completions
// at its /v1, the key that names GitHub Copilot, and the models picked for
// it, each once, with their prompt and output limits as Copilot CLI's
// providers.json has them (copilotBlock), their reasoning levels in
// Copilot's words, and whether they see images.
func copilotAppWant(gw string) copilotAppWanted {
	w := copilotAppWanted{BaseURL: strings.TrimRight(gw, "/") + "/v1", Auth: "Bearer " + agentKeyAt("copilot-app", gw)}
	seen := map[string]bool{}
	for _, m := range sharedModels("copilot-app") {
		if m.ID == "" || seen[m.ID] {
			continue
		}
		seen[m.ID] = true
		e := copilotAppWantModel{ModelID: m.ID, Name: m.Name}
		if e.Name == "" {
			e.Name = m.ID
		}
		out := maxTokens(m)
		if out > 0 {
			e.Out = sql.NullInt64{Int64: int64(out), Valid: true}
		}
		if m.Context > 0 {
			prompt := m.Context
			if out > 0 && out < prompt {
				prompt -= out
			}
			e.Prompt = sql.NullInt64{Int64: int64(prompt), Valid: true}
		}
		if l := copilotEfforts(m.Efforts); len(l) > 0 {
			b, _ := json.Marshal(l)
			e.Efforts = sql.NullString{String: string(b), Valid: true}
		}
		if m.Images {
			e.Vision = 1
		}
		w.Models = append(w.Models, e)
	}
	return w
}

// copilotAppWired says GitHub Copilot's database at path has magpie's
// row, read without writing a byte beside it.
func copilotAppWired(path string) bool {
	if _, err := os.Stat(path); err != nil {
		return false
	}
	db, closeDB, err := sessions.OpenLiveReadOnly(path)

	if err != nil {
		return false
	}
	defer closeDB()
	var account sql.NullString
	if err := db.QueryRow(`SELECT account_id FROM model_providers WHERE id = ?`, copilotAppRow).Scan(&account); err != nil {
		return false
	}
	return !account.Valid
}

// copilotAppPart is what of magpie's row a running GitHub Copilot may hold
// since it started: the row's settings and its models; "" with no row of
// magpie's, or none to be read.
func copilotAppPart(path string) string {
	if _, err := os.Stat(path); err != nil {
		return ""
	}
	db, closeDB, err := sessions.OpenLiveReadOnly(path)

	if err != nil {
		return ""
	}
	defer closeDB()
	var settings string
	if err := db.QueryRow(`SELECT coalesce(settings_json, '') FROM model_providers WHERE id = ? AND account_id IS NULL`, copilotAppRow).Scan(&settings); err != nil {
		return ""
	}
	var b strings.Builder
	b.WriteString(settings)
	rows, err := db.Query(`SELECT model_id, display_name, coalesce(max_prompt_tokens, -1), coalesce(max_output_tokens, -1), coalesce(supported_reasoning_efforts, ''), supports_vision FROM provider_models WHERE provider_id = ? ORDER BY id`, copilotAppRow)
	if err != nil {
		return ""
	}
	defer rows.Close()
	for rows.Next() {
		var id, name, efforts string
		var prompt, out, vision int64
		if rows.Scan(&id, &name, &prompt, &out, &efforts, &vision) != nil {
			return ""
		}
		fmt.Fprintf(&b, "\n%s\t%s\t%d\t%d\t%s\t%d", id, name, prompt, out, efforts, vision)
	}
	if rows.Err() != nil {
		return ""
	}
	return b.String()
}

// copilotAppHave is magpie's row as the database has it.
type copilotAppHave struct {
	Type, Settings string
}

// copilotAppTx is the transaction an edit of GitHub Copilot's database
// runs in.
type copilotAppTx struct {
	ctx context.Context
	tx  *sql.Tx
}

// copilotAppEdit runs fn on GitHub Copilot's database at path, in one
// immediate transaction that waits on the app's own writes. A database
// that isn't there yet, or one without the columns magpie writes, is left
// alone.
func copilotAppEdit(path string, fn func(e *copilotAppTx, have *copilotAppHave) error) error {
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return errCopilotAppNoDB
	} else if err != nil {
		return err
	}
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(path), RawQuery: "_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_txlock=immediate"}
	if len(u.Path) >= 2 && u.Path[1] == ':' {
		u.Path = "/" + u.Path
	}
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	ctx := context.Background()
	if err := copilotAppSchema(ctx, db); err != nil {
		return err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("GitHub Copilot's settings: %w", err)
	}
	defer tx.Rollback()
	var have copilotAppHave
	var account sql.NullString
	h := &have
	switch err := tx.QueryRowContext(ctx, `SELECT type, settings_json, account_id FROM model_providers WHERE id = ?`, copilotAppRow).Scan(&have.Type, &have.Settings, &account); {
	case errors.Is(err, sql.ErrNoRows):
		h = nil
	case err != nil:
		return fmt.Errorf("GitHub Copilot's settings: %w", err)
	case account.Valid:
		return errCopilotAppAccount
	}
	if err := fn(&copilotAppTx{ctx: ctx, tx: tx}, h); err != nil {
		return err
	}
	return tx.Commit()
}

// copilotAppColumns are the columns of each table magpie reads or writes;
// a database without one of them isn't one magpie knows how to write.
var copilotAppColumns = map[string][]string{
	"model_providers": {"id", "name", "type", "settings_json", "account_id", "updated_at"},
	"provider_models": {"id", "provider_id", "model_id", "display_name", "max_prompt_tokens", "max_output_tokens", "supported_reasoning_efforts", "supports_vision", "updated_at"},
}

// copilotAppSchema checks the database has the tables and columns magpie
// writes, as GitHub Copilot made them.
func copilotAppSchema(ctx context.Context, db *sql.DB) error {
	for table, want := range copilotAppColumns {
		rows, err := db.QueryContext(ctx, `SELECT name FROM pragma_table_info(?)`, table)
		if err != nil {
			return fmt.Errorf("GitHub Copilot's settings: %w", err)
		}
		var cols []string
		for rows.Next() {
			var n string
			if err := rows.Scan(&n); err != nil {
				rows.Close()
				return fmt.Errorf("GitHub Copilot's settings: %w", err)
			}
			cols = append(cols, n)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return fmt.Errorf("GitHub Copilot's settings: %w", err)
		}
		for _, c := range want {
			if !slices.Contains(cols, c) {
				return errCopilotAppUnknown
			}
		}
	}
	return nil
}

// copilotAppNow is the time as GitHub Copilot's tables write it.
const copilotAppNow = `strftime('%Y-%m-%dT%H:%M:%fZ', 'now')`

// copilotAppSettings is the settings_json of magpie's row: have's (the
// row's as it is, "" for a new one) with magpie's address, Chat
// Completions, no key of the keychain's and magpie's Authorization in its
// headers, every other setting and header kept. One that isn't a JSON
// object, or headers that aren't one in a string, is unknown.
func copilotAppSettings(have, baseURL, auth string) ([]byte, error) {
	raw := []byte(have)
	if strings.TrimSpace(have) == "" {
		raw = []byte(`{}`)
	}
	if !json.Valid(raw) || !gjson.ParseBytes(raw).IsObject() {
		return nil, errCopilotAppUnknown
	}
	headers := []byte(`{}`)
	if h := gjson.GetBytes(raw, "headersJson"); h.Exists() && h.Type != gjson.Null {
		if h.Type != gjson.String {
			return nil, errCopilotAppUnknown
		}
		if s := strings.TrimSpace(h.Str); s != "" {
			if !json.Valid([]byte(s)) || !gjson.Parse(s).IsObject() {
				return nil, errCopilotAppUnknown
			}
			headers = []byte(s)
		}
	}
	// an authorization header written in another case is the same header
	var drop []string
	gjson.ParseBytes(headers).ForEach(func(k, _ gjson.Result) bool {
		if strings.EqualFold(k.Str, "Authorization") && k.Str != "Authorization" {
			drop = append(drop, k.Str)
		}
		return true
	})
	for _, k := range drop {
		var m map[string]json.RawMessage
		json.Unmarshal(headers, &m)
		delete(m, k)
		headers, _ = json.Marshal(m)
	}
	authJSON, _ := json.Marshal(auth)
	headers = jsonSetKeys(headers, []jsonKV{{"Authorization", authJSON}})
	str := func(s string) []byte { b, _ := json.Marshal(s); return b }
	return jsonSetKeys(raw, []jsonKV{
		{"baseUrl", str(baseURL)},
		{"wireApi", str("completions")},
		{"authKind", str("none")},
		{"headersJson", str(string(headers))},
	}), nil
}

// copilotAppWire is the edit that puts want in as magpie's row: a new
// one, or the one there with magpie's settings over it, and magpie's
// models, each a row of its own. A model the user put in magpie's row
// (one whose id isn't magpie's) stays, and magpie's of the same model is
// left out. Nothing is written when nothing would change.
func copilotAppWire(want copilotAppWanted) func(e *copilotAppTx, have *copilotAppHave) error {
	return func(e *copilotAppTx, have *copilotAppHave) error {
		cur := ""
		if have != nil {
			cur = have.Settings
		}
		settings, err := copilotAppSettings(cur, want.BaseURL, want.Auth)
		if err != nil {
			return err
		}
		switch {
		case have == nil:
			if _, err := e.tx.ExecContext(e.ctx, `INSERT INTO model_providers (id, name, type, settings_json) VALUES (?, 'magpie', 'custom', ?)`, copilotAppRow, string(settings)); err != nil {
				return fmt.Errorf("GitHub Copilot's settings: %w", err)
			}
		case have.Type != "custom" || !bytes.Equal(settings, []byte(have.Settings)):
			if _, err := e.tx.ExecContext(e.ctx, `UPDATE model_providers SET type = 'custom', settings_json = ?, updated_at = `+copilotAppNow+` WHERE id = ?`, string(settings), copilotAppRow); err != nil {
				return fmt.Errorf("GitHub Copilot's settings: %w", err)
			}
		}
		type row struct {
			modelID, name string
			prompt, out   sql.NullInt64
			efforts       sql.NullString
			vision        int
		}
		ours := map[string]row{}
		theirs := map[string]bool{}
		rows, err := e.tx.QueryContext(e.ctx, `SELECT id, model_id, display_name, max_prompt_tokens, max_output_tokens, supported_reasoning_efforts, supports_vision FROM provider_models WHERE provider_id = ?`, copilotAppRow)
		if err != nil {
			return fmt.Errorf("GitHub Copilot's settings: %w", err)
		}
		for rows.Next() {
			var id string
			var r row
			if err := rows.Scan(&id, &r.modelID, &r.name, &r.prompt, &r.out, &r.efforts, &r.vision); err != nil {
				rows.Close()
				return fmt.Errorf("GitHub Copilot's settings: %w", err)
			}
			if strings.HasPrefix(id, copilotAppModel) {
				ours[id] = r
			} else {
				theirs[r.modelID] = true
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return fmt.Errorf("GitHub Copilot's settings: %w", err)
		}
		keep := map[string]bool{}
		for _, m := range want.Models {
			if !theirs[m.ModelID] {
				keep[copilotAppModel+m.ModelID] = true
			}
		}
		// what goes, first: a model the user renamed in the app may hold
		// the model id one of magpie's takes
		for id := range ours {
			if keep[id] {
				continue
			}
			if _, err := e.tx.ExecContext(e.ctx, `DELETE FROM provider_models WHERE id = ?`, id); err != nil {
				return fmt.Errorf("GitHub Copilot's settings: %w", err)
			}
		}
		for _, m := range want.Models {
			id := copilotAppModel + m.ModelID
			if !keep[id] {
				continue
			}
			h, ok := ours[id]
			switch {
			case !ok:
				if _, err := e.tx.ExecContext(e.ctx, `INSERT INTO provider_models (id, provider_id, model_id, display_name, max_prompt_tokens, max_output_tokens, supported_reasoning_efforts, supports_vision) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
					id, copilotAppRow, m.ModelID, m.Name, m.Prompt, m.Out, m.Efforts, m.Vision); err != nil {
					return fmt.Errorf("GitHub Copilot's settings: %w", err)
				}
			case h.modelID != m.ModelID || h.name != m.Name || h.prompt != m.Prompt || h.out != m.Out || h.efforts != m.Efforts || h.vision != m.Vision:
				if _, err := e.tx.ExecContext(e.ctx, `UPDATE provider_models SET model_id = ?, display_name = ?, max_prompt_tokens = ?, max_output_tokens = ?, supported_reasoning_efforts = ?, supports_vision = ?, updated_at = `+copilotAppNow+` WHERE id = ?`,
					m.ModelID, m.Name, m.Prompt, m.Out, m.Efforts, m.Vision, id); err != nil {
					return fmt.Errorf("GitHub Copilot's settings: %w", err)
				}
			}
		}
		return nil
	}
}

// copilotAppUnwire is the edit that takes magpie's row out, as
// delete_model_provider does: its models go by the table's cascade, and a
// chat on it is left with no provider (sessions.provider_id's SET NULL).
func copilotAppUnwire(e *copilotAppTx, have *copilotAppHave) error {
	if have == nil {
		return nil
	}
	if _, err := e.tx.ExecContext(e.ctx, `DELETE FROM model_providers WHERE id = ?`, copilotAppRow); err != nil {
		return fmt.Errorf("GitHub Copilot's settings: %w", err)
	}
	return nil
}
