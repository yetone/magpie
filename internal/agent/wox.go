package agent

// Wox (github.com/Wox-launcher/Wox; asked for on X) is a launcher for
// macOS, Windows and Linux with an AI chat. It keeps its settings in
// wox.db, a SQLite database (journal DELETE) in its user data folder:
// the path ~/.wox/.userdata.location holds, ~/.wox/wox-user as Wox writes
// it there on its first start (util/location.go). The AI providers are
// one row of wox_settings (gorm's table for WoxSetting {Key primaryKey,
// Value}), key "AIProviders", whose value is json.Marshal of
// []setting.AIProvider:
//
//	[…, {"Name":"magpie","Alias":"","ApiKey":"magpie-wox",
//	     "Host":"http://127.0.0.1:3425/v1"}]
//
// Since 2.4.9 Wox has a provider type of its own for magpie
// (ai/provider_magpie.go): OpenAI's chat completions at Host, its model
// list from Host/models, a blank Host read as http://127.0.0.1:3425/v1 and
// a blank ApiKey as magpie-wox, which is gateway.TokenFor("wox"); every
// request says User-Agent: Wox. Wox tells its providers apart by Name and
// Alias (isAIModelProviderConfigured), so magpie's is the one named magpie
// with no alias. Connect puts the gateway's address and the key that names
// Wox there (a new entry, or the Host and ApiKey of one the user had), and
// the array is edited in place: the user's other providers, and every
// other field of magpie's (ReasoningEffort), stay byte for byte. One of the
// user's own that pointed elsewhere is kept aside and put back by
// Disconnect; one magpie added is taken out. The chat's default model is
// left to Wox, which drops one whose provider is gone by itself
// (EnsureDefaultModelValid). The models are the gateway's /v1/models as
// asked with Wox's key, so a pick on the Agents page reaches Wox's model
// list with nothing written.
//
// Wox reads AIProviders once and keeps it (WoxSettingValue.Get), and its
// Settings save the whole list it holds: a Wox running while magpie writes
// sees none of it, and would write it away with a change of its own AI
// settings. So the row says to restart Wox, and offers a Restart on macOS
// (restartApps). Wox's cloud sync isn't told of magpie's write (no oplog
// row), so it reaches no other computer of the user's. A portable Wox (a
// wox-user folder beside its executable) isn't found.

import (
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

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/sessions"
	_ "github.com/yetone/magpie/internal/sqlitedb"
)

// woxMac is Wox's macOS bundle (assets/mac/Info.plist: com.github.wox,
// executable wox).
var woxMac = desktopApp{id: "com.github.wox", names: []string{"Wox.app"}}

// woxProc is Wox's process: wox in the .app; on Linux the deb's and rpm's
// /usr/bin/wox, and the AppImage's usr/bin/wox in its mount.
var woxProc = []string{`Wox\.app/Contents/MacOS/wox( |$)`, `/usr/bin/wox( |$)`}

// woxKey is the key of Wox's AI providers in wox_settings.
const woxKey = "AIProviders"

// woxDefaultHost is the Host Wox's magpie provider takes when it has
// none (magpieDefaultHost).
const woxDefaultHost = "http://127.0.0.1:3425/v1"

var noticeWox = newNotice("If Wox is open, restart it to use magpie's models in its AI chat.")

// errWoxNoDB is a change asked for before Wox made its settings.
var errWoxNoDB = errors.New("Wox hasn't made its settings yet: open Wox once, then try again")

// errWoxUnknown is a database or a value magpie can't read as Wox writes
// it.
var errWoxUnknown = errors.New("Wox's settings aren't laid out as magpie knows them, so magpie leaves them alone")

// woxDB is Wox's wox.db for home: in the folder ~/.wox/.userdata.location
// names (a leading ~ is home, and line breaks are dropped, as Wox reads
// it), ~/.wox/wox-user where there is none.
func woxDB(home string) string {
	dir := filepath.Join(home, ".wox")
	data := filepath.Join(dir, "wox-user")
	if b, err := os.ReadFile(filepath.Join(dir, ".userdata.location")); err == nil {
		s := string(b)
		if strings.HasPrefix(s, "~") && (len(s) == 1 || s[1] == '/' || s[1] == '\\') {
			s = filepath.Join(home, s[1:])
		}
		if s = strings.ReplaceAll(s, "\n", ""); s != "" && !strings.HasPrefix(s, "~") {
			data = s
		}
	}
	return filepath.Join(data, "wox.db")
}

func wox(home string) *Agent {
	path := woxDB(home)
	keys := func(p string) (entry, added string) { return "wox:" + p + ":entry", "wox:" + p + ":added" }
	wired := func() bool {
		p := woxDB(home)
		list, ok := woxRead(p)
		if !ok {
			return false
		}
		conns, i, err := woxEntries(list)
		if err != nil || i < 0 {
			return false
		}
		if woxHostIs(conns[i], woxHost(gateway.URL())) {
			return true
		}
		ke, ka := keys(p)
		return len(peek(ke, ka)) > 0
	}
	write := func(on bool) error {
		p := woxDB(home)
		ke, ka := keys(p)
		if !on {
			was := peek(ke)[ke]
			err := woxEdit(p, func(list string) (string, error) {
				return woxUnwire(list, json.RawMessage(was))
			})
			if err == nil {
				forget(ke, ka)
			}
			return err
		}
		gw := gateway.URL()
		return woxEdit(p, func(list string) (string, error) {
			conns, i, err := woxEntries(list)
			if err != nil {
				return "", err
			}
			// what the user had is kept before magpie writes over it, and
			// only the first time: one magpie wrote is no value of theirs
			if had := peek(ke, ka); len(had) == 0 {
				if i < 0 {
					stash(map[string]string{ka: "1"})
				} else if next, _ := woxWire(list, woxHost(gw), agentKeyAt("wox", gw)); next != list {
					stash(map[string]string{ke: string(conns[i])})
				}
			}
			return woxWire(list, woxHost(gw), agentKeyAt("wox", gw))
		})
	}
	return &Agent{
		ID: "wox", Name: "Wox", Icon: "wox",
		Path: path,
		// Wox's requests say User-Agent: Wox (openai_client.go)
		UA: []string{"wox"},
		// installed on a Mac, or a Wox that has run here (Windows' is a
		// portable exe with no folder of its own), or holding magpie's
		// provider still, which a Disconnect then takes out
		detect: func() bool {
			return runtime.GOOS == "darwin" && macBundle(woxMac) || isFile(woxDB(home)) || wired()
		},
		Notice: func() string {
			if wired() && Running(woxProc...) {
				return noticeWox.String()
			}
			return ""
		},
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
				return []Option{{Value: magpieID, Label: "magpie", Icon: "magpie", Note: "every magpie model in Wox's AI chat"}}
			},
		}},
	}
}

// woxHost is the Host of magpie's provider for a gateway at gw: its /v1,
// where Wox's client adds chat/completions and models.
func woxHost(gw string) string { return strings.TrimRight(gw, "/") + "/v1" }

// woxProvider is an AIProvider of Wox's as Wox reads one (Go's json:
// names in any case).
type woxProvider struct {
	Name, Alias, ApiKey, Host string
}

func woxParse(raw json.RawMessage) woxProvider {
	var p woxProvider
	json.Unmarshal(raw, &p)
	return p
}

// woxHostIs says the provider's Host, as Wox's magpie provider takes it
// (blank is its default), is host.
func woxHostIs(raw json.RawMessage, host string) bool {
	h := strings.TrimSpace(woxParse(raw).Host)
	if h == "" {
		h = woxDefaultHost
	}
	return strings.TrimRight(h, "/") == strings.TrimRight(host, "/")
}

// woxEntries are the providers of list as written, and the place of
// magpie's among them (-1 for none): the first named magpie with no alias.
// No list ("" or null) is none. A list that isn't a JSON array of objects
// is an error: Wox wouldn't read it as its providers, and magpie leaves
// it alone.
func woxEntries(list string) (out []json.RawMessage, i int, err error) {
	i = -1
	if s := strings.TrimSpace(list); s == "" || s == "null" {
		return nil, i, nil
	}
	if !json.Valid([]byte(list)) || !gjson.Parse(list).IsArray() || json.Unmarshal([]byte(list), &out) != nil {
		return nil, -1, errWoxUnknown
	}
	for j, e := range out {
		if !gjson.ParseBytes(e).IsObject() {
			return nil, -1, errWoxUnknown
		}
		if p := woxParse(e); i < 0 && p.Name == magpieID && p.Alias == "" {
			i = j
		}
	}
	return out, i, nil
}

// woxWire is list with magpie's provider at host with key: a new one
// after the rest, or the one there with its Host and ApiKey set and every
// other byte kept. The list is given back as it was when Wox would read
// the same address and key from it already.
func woxWire(list, host, key string) (string, error) {
	conns, i, err := woxEntries(list)
	if err != nil {
		return "", err
	}
	if i < 0 {
		b, err := json.Marshal(woxProvider{Name: magpieID, Alias: "", ApiKey: key, Host: host})
		if err != nil {
			return "", err
		}
		return string(joinRaw(append(conns, b))), nil
	}
	p := woxParse(conns[i])
	k := strings.TrimSpace(p.ApiKey)
	if k == "" {
		k = gateway.TokenFor("wox")
	}
	if woxHostIs(conns[i], host) && k == key {
		return list, nil
	}
	conns[i] = jsonSetKeys(conns[i], []jsonKV{{"Host", tinycastJSON(host)}, {"ApiKey", tinycastJSON(key)}})
	return string(joinRaw(conns)), nil
}

// woxUnwire is list with magpie's provider taken out, or was in its place
// where magpie wrote over one of the user's; "" when no provider is left,
// which takes the row out (Wox's default is none).
func woxUnwire(list string, was json.RawMessage) (string, error) {
	conns, i, err := woxEntries(list)
	if err != nil || i < 0 {
		return list, err
	}
	if len(was) > 0 && json.Valid(was) && gjson.ParseBytes(was).IsObject() {
		conns[i] = was
	} else {
		conns = slices.Delete(conns, i, i+1)
	}
	if len(conns) == 0 {
		return "", nil
	}
	return string(joinRaw(conns)), nil
}

// woxRead is the AIProviders value in Wox's database at path ("" for no
// row), read without writing a byte beside it; false when it can't be
// read.
func woxRead(path string) (string, bool) {
	if _, err := os.Stat(path); err != nil {
		return "", false
	}
	db, closeDB, err := sessions.OpenLiveReadOnly(path)
	if err != nil {
		return "", false
	}
	defer closeDB()
	var v string
	switch err := db.QueryRow(`SELECT value FROM wox_settings WHERE key = ?`, woxKey).Scan(&v); {
	case errors.Is(err, sql.ErrNoRows):
		return "", true
	case err != nil:
		return "", false
	}
	return v, true
}

// woxPart is magpie's provider as a running Wox holds it since it
// started: what a Restart is offered for when it changes (appReads), not
// the rest of the database, which Wox writes often.
func woxPart(path string) string {
	list, ok := woxRead(path)
	if !ok {
		return ""
	}
	conns, i, err := woxEntries(list)
	if err != nil || i < 0 {
		return ""
	}
	return string(conns[i])
}

// woxEdit runs fn on the AIProviders value of Wox's database at path ("" for
// no row), in one immediate transaction that waits on Wox's own writes,
// and writes what it gives back: nothing when that is the same, the row
// taken out for "". A database that isn't there yet, or one without the
// table magpie writes, is left alone.
func woxEdit(path string, fn func(list string) (string, error)) error {
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return errWoxNoDB
	} else if err != nil {
		return err
	}
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(path), RawQuery: "_pragma=busy_timeout(5000)&_txlock=immediate"}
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
	if err := woxSchema(ctx, db); err != nil {
		return err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("Wox's settings: %w", err)
	}
	defer tx.Rollback()
	var list string
	had := true
	switch err := tx.QueryRowContext(ctx, `SELECT value FROM wox_settings WHERE key = ?`, woxKey).Scan(&list); {
	case errors.Is(err, sql.ErrNoRows):
		had = false
	case err != nil:
		return fmt.Errorf("Wox's settings: %w", err)
	}
	next, err := fn(list)
	if err != nil {
		return err
	}
	switch {
	case next == list:
		return nil
	case next == "":
		if !had {
			return nil
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM wox_settings WHERE key = ?`, woxKey)
	case had:
		_, err = tx.ExecContext(ctx, `UPDATE wox_settings SET value = ? WHERE key = ?`, next, woxKey)
	default:
		_, err = tx.ExecContext(ctx, `INSERT INTO wox_settings (key, value) VALUES (?, ?)`, woxKey, next)
	}
	if err != nil {
		return fmt.Errorf("Wox's settings: %w", err)
	}
	return tx.Commit()
}

// woxSchema checks the database has wox_settings with the columns magpie
// reads and writes, as Wox's gorm made it.
func woxSchema(ctx context.Context, db *sql.DB) error {
	rows, err := db.QueryContext(ctx, `SELECT name FROM pragma_table_info('wox_settings')`)
	if err != nil {
		return fmt.Errorf("Wox's settings: %w", err)
	}
	defer rows.Close()
	var cols []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return fmt.Errorf("Wox's settings: %w", err)
		}
		cols = append(cols, n)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("Wox's settings: %w", err)
	}
	if !slices.Contains(cols, "key") || !slices.Contains(cols, "value") {
		return errWoxUnknown
	}
	return nil
}
