package agent

// PI-Desktop (vastsa/pi-desktop, net.aiuo.pi-desktop; connor_yang on
// Discord) is an Electron app on Pi's own library. Its host (host-core,
// Rust) keeps the providers its model picker lists in pi.sqlite in its data
// folder (sessions.PIDesktopDataIn): one row of the table providers each,
// its models a list in the row's config_json, its key in a file of its own.
// As v0.23.0's host-core writes them (providers/repository.rs,
// credentials.rs, secrets.rs, db/schema.rs at user_version 33):
//
//	providers(id, name, vendor_key 'custom', type/protocol
//	  'openai_compatible', api_style 'chat_completions', auth_kind
//	  'api_key_and_base_url', base_url <gateway>/v1, enabled 1,
//	  secret_ref 'secret:provider:<id>:api_key', default_model_id <first>,
//	  config_json {"models":[{"id","alias","contextWindow","maxTokens",
//	  "thinkingLevels",…}]}, created_at/updated_at ms, owner_plugin_id NULL)
//	secrets_meta(secret_ref, 'provider', <id>, 'api_key', 'file_fallback', ms)
//	secrets/<sha256 hex of secret_ref>.bin: base64 of nonce ‖ AES-256-GCM
//	  ciphertext ‖ tag, under the 32 bytes of secrets/.machine-key
//
// The host reads the table on every providers.list and a row's key when a
// turn starts, so a row written beside it is picked up as one PI-Desktop's
// Settings › Providers would have added; but its window asks providers.list
// at start and after a change made in its own Settings only
// (refreshProviders), so a running PI-Desktop lists magpie's row, or stops
// listing it, once it is opened again (seen on 0.23.0): the row's Notice
// says so, and the Agents row's Restart reopens it (apprestart.go). magpie's row is its own, id
// "magpie" (the host's own ids are UUIDs, a plugin's "plugin:…"), on Chat
// Completions at the gateway's /v1 with the key that names PI-Desktop: its
// requests carry pi-ai's "pi (…)" User-Agent, which would read as Pi's. The
// row is edited in one immediate transaction that waits on the host's; a
// sync keeps the name, on/off, default_model_id (while still served), the
// rest of its config_json (headers, limits, compatibility), and per-model
// fields the user or PI-Desktop saved on existing models in
// config_json.models (#10859). Disconnect
// deletes the row as providers.delete does: its key's file and
// secrets_meta row with it, its cached models by the table's cascade.

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/sessions"
	_ "github.com/yetone/magpie/internal/sqlitedb"
)

// piDesktopApp is PI-Desktop's macOS bundle (apps/desktop/package.json's
// build: appId net.aiuo.pi-desktop, productName PI-Desktop).
var piDesktopApp = desktopApp{id: "net.aiuo.pi-desktop", names: []string{"PI-Desktop.app"}}

// piDesktopID is magpie's row in PI-Desktop's providers.
const piDesktopID = "magpie"

// piDesktopSecretRef is the name PI-Desktop keeps a provider's key under
// (secret_ref_for_provider).
const piDesktopSecretRef = "secret:provider:" + piDesktopID + ":api_key"

// piDesktopAliasMax is the longest model alias PI-Desktop saves
// (MAX_MODEL_ALIAS_CHARS); a longer one fails its validation.
const piDesktopAliasMax = 60

// piDesktopColumns are the columns of providers magpie writes; a database
// without one of them isn't one magpie knows how to write.
var piDesktopColumns = []string{"id", "name", "vendor_key", "type", "protocol", "api_style", "auth_kind", "base_url", "enabled", "secret_ref", "default_model_id", "config_json", "created_at", "updated_at", "owner_plugin_id"}

// errPIDesktopNoDB is a change asked for before PI-Desktop made its
// database and its key.
var errPIDesktopNoDB = errors.New("PI-Desktop hasn't made its settings yet: open PI-Desktop once, then try again")

// errPIDesktopPlugin is a row of magpie's id a plugin of PI-Desktop's owns.
var errPIDesktopPlugin = errors.New("PI-Desktop's provider \"magpie\" belongs to one of its plugins, so magpie leaves it alone")

// piDesktopOS is the system PI-Desktop's folders are looked for on; tests
// stand in another.
var piDesktopOS = runtime.GOOS

// piDesktopProc is PI-Desktop's main process: the .app's executable
// PI-Desktop (its Info.plist), PI-Desktop.exe on Windows (electron-builder's
// win.executableName), pi-desktop on Linux (linux.executableName); never
// its helpers or its host-core, which are named apart.
var piDesktopProc = []string{`PI-Desktop\.app/Contents/MacOS/PI-Desktop( |$)`, `(^|[/\\])PI-Desktop\.exe`, `^([^ ]*/)?pi-desktop( |$)`}

var noticePIDesktop = newNotice("PI-Desktop reads its providers at start-up — restart PI-Desktop to see magpie's models in its model picker.")

// piDesktopPart is what of magpie's row a running PI-Desktop holds since
// it started (its model picker's list): the row's address, its models and
// whether it is on; "" with no row of magpie's, or none to be read.
func piDesktopPart(dir string) string {
	path := filepath.Join(dir, "pi.sqlite")
	if _, err := os.Stat(path); err != nil {
		return ""
	}
	db, closeDB, err := sessions.OpenLiveReadOnly(path)

	if err != nil {
		return ""
	}
	defer closeDB()
	var base, def sql.NullString
	var on sql.NullInt64
	var config string
	if err := db.QueryRow(`SELECT base_url, default_model_id, enabled, coalesce(config_json, '') FROM providers WHERE id = ? AND owner_plugin_id IS NULL`, piDesktopID).Scan(&base, &def, &on, &config); err != nil {
		return ""
	}
	return fmt.Sprintf("%s\n%s\n%d\n%s", base.String, def.String, on.Int64, gjson.Get(config, "models").Raw)
}

// piDesktopDir is PI-Desktop's data folder on this system, or why it isn't
// known.
func piDesktopDir(home string) (string, error) {
	return sessions.PIDesktopDataIn(piDesktopOS, home, sessions.PIDesktopAppData(piDesktopOS, home))
}

func piDesktop(home string) *Agent {
	dir, _ := piDesktopDir(home)
	if dir == "" {
		dir = filepath.Join(home, ".pi-desktop")
	}
	write := func(on bool) error {
		d, err := piDesktopDir(home)
		if err != nil {
			return err
		}
		if !on {
			return piDesktopEdit(d, piDesktopUnwire)
		}
		r := piDesktopRowFor(gateway.URL())
		r.KeepPrefix = true
		return piDesktopEdit(d, piDesktopWire(r))
	}
	wired := func() bool {
		d, err := piDesktopDir(home)
		return err == nil && piDesktopWired(d)
	}
	a := &Agent{
		ID: "pi-desktop", Name: "PI-Desktop", Icon: "pi-desktop",
		Notice: func() string {
			if wired() && Running(piDesktopProc...) {
				return noticePIDesktop.String()
			}
			return ""
		},
		// pi-ai says "pi (…)"; a User-Agent of its own given in a
		// provider's headers ("pi-desktop/0.1.0") names it apart from
		// Pi, whose "pi-" would take it otherwise (#1966, dgmico)
		UA:  []string{"pi-desktop"},
		Dir: dir, Path: filepath.Join(dir, "pi.sqlite"),
		detect: func() bool {
			d, err := piDesktopDir(home)
			return err == nil && isDir(d) || macBundle(piDesktopApp)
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
				return []Option{{Value: magpieID, Label: "magpie", Icon: "magpie", Note: "every magpie model in PI-Desktop's model picker"}}
			},
		}},
	}
	a.through = func(prefix string) error {
		d, err := piDesktopDir(home)
		if err != nil {
			return err
		}
		if !piDesktopWired(d) {
			return errors.New("PI-Desktop isn't on magpie")
		}
		r := piDesktopRowFor(gateway.URL())
		r.BaseURL = prefix + r.BaseURL
		return piDesktopEdit(d, piDesktopWire(r))
	}
	return a
}

// PIDesktopThrough points magpie's row in PI-Desktop's providers (a,
// PI-Desktop) at the gateway through prefix, an address a local proxy
// takes the gateway's after (billion-context's
// http://127.0.0.1:8787/bili/), "" for the gateway itself. PI-Desktop must
// be on magpie already. bili has no plugin for PI-Desktop, whose host
// loads no Pi package (its extensions come from ~/.pi/agent/extensions,
// trusted one by one); the row's base_url, an address PI-Desktop's own
// Settings edits, takes bili's /bili/ prefix as any client's does. A sync
// keeps it (KeepPrefix).
func PIDesktopThrough(a *Agent, prefix string) error {
	if a == nil || a.ID != "pi-desktop" || a.through == nil {
		return fmt.Errorf("not PI-Desktop")
	}
	return a.through(prefix)
}

// PIDesktopURL is the base_url of magpie's row in PI-Desktop's providers
// (a, PI-Desktop), "" without one.
func PIDesktopURL(a *Agent) string {
	if a == nil {
		return ""
	}
	path := filepath.Join(a.Dir, "pi.sqlite")
	if _, err := os.Stat(path); err != nil {
		return ""
	}
	db, closeDB, err := sessions.OpenLiveReadOnly(path)

	if err != nil {
		return ""
	}
	defer closeDB()
	var base sql.NullString
	if db.QueryRow(`SELECT base_url FROM providers WHERE id = ? AND owner_plugin_id IS NULL`, piDesktopID).Scan(&base) != nil {
		return ""
	}
	return base.String
}

// piDesktopPrefix is the prefix the address v reaches base, the gateway's
// /v1, behind: a local proxy's route on loopback before it
// (PIDesktopThrough), or billion-context's lane before the gateway where
// it was before its port moved; "" when v is the gateway itself or
// anywhere else.
func piDesktopPrefix(v, base string) string {
	v = strings.TrimSuffix(strings.TrimSpace(v), "/")
	if p, ok := strings.CutSuffix(v, base); ok && p != "" && loopbackWithPath(strings.TrimSuffix(p, "/")) {
		return p
	}
	return biliToMagpie(v)
}

// piDesktopModel is a model of a provider row's config_json.models, as
// PI-Desktop's ModelBinding serializes one.
type piDesktopModel struct {
	ID                   string   `json:"id"`
	Alias                string   `json:"alias,omitempty"`
	ContextWindow        int      `json:"contextWindow"`
	MaxTokens            int      `json:"maxTokens"`
	ThinkingLevels       []string `json:"thinkingLevels"`
	DefaultThinkingLevel *string  `json:"defaultThinkingLevel"`
	SupportsImages       *bool    `json:"supportsImages,omitempty"`
}

// piDesktopRow is what magpie writes of its row: its endpoint, key and
// models.
type piDesktopRow struct {
	BaseURL string
	Key     string
	Models  []piDesktopModel
	// KeepPrefix keeps a prefix the row's address has before the
	// gateway's (piDesktopPrefix) in front of BaseURL: a sync's
	KeepPrefix bool
}

// piDesktopRowFor is magpie's row for a gateway at gw: its Chat
// Completions, the key that names PI-Desktop, and the models picked for
// it, each once, with their windows, output limits, thinking levels (Pi's
// own names, as Pi is offered them) and image input. A level is asked for
// at medium by default, where the model has it, as Pi does.
func piDesktopRowFor(gw string) piDesktopRow {
	r := piDesktopRow{BaseURL: strings.TrimRight(gw, "/") + "/v1", Key: agentKeyAt("pi-desktop", gw), Models: []piDesktopModel{}}
	seen := map[string]bool{}
	for _, m := range sharedModels("pi-desktop") {
		if m.ID == "" || seen[m.ID] {
			continue
		}
		seen[m.ID] = true
		e := piModelOn(m, gw, false, "openai-completions")
		pm := piDesktopModel{ID: m.ID, ContextWindow: piDesktopU32(m.Context), MaxTokens: piDesktopU32(maxTokens(m)), ThinkingLevels: piSupported(e)}
		if m.Name != "" && m.Name != m.ID {
			pm.Alias = piDesktopAlias(m.Name)
		}
		def := pm.ThinkingLevels[0]
		for _, l := range pm.ThinkingLevels {
			if l == "medium" {
				def = l
			}
		}
		pm.DefaultThinkingLevel = &def
		if m.Images {
			t := true
			pm.SupportsImages = &t
		}
		r.Models = append(r.Models, pm)
	}
	return r
}

// piDesktopU32 is n as PI-Desktop's u32 limits take it: 0 (its default)
// for none, and at most 2³²-1.
func piDesktopU32(n int) int {
	if n <= 0 {
		return 0
	}
	return min(n, 1<<32-1)
}

// piDesktopAlias is name cut to the characters PI-Desktop keeps in an
// alias.
func piDesktopAlias(name string) string {
	name = strings.TrimSpace(name)
	if utf8.RuneCountInString(name) <= piDesktopAliasMax {
		return name
	}
	return strings.TrimSpace(string([]rune(name)[:piDesktopAliasMax]))
}

// piDesktopWired says PI-Desktop's database in dir has magpie's row, read
// without writing a byte beside it.
func piDesktopWired(dir string) bool {
	path := filepath.Join(dir, "pi.sqlite")
	if _, err := os.Stat(path); err != nil {
		return false
	}
	db, closeDB, err := sessions.OpenLiveReadOnly(path)

	if err != nil {
		return false
	}
	defer closeDB()
	var owner sql.NullString
	if err := db.QueryRow(`SELECT owner_plugin_id FROM providers WHERE id = ?`, piDesktopID).Scan(&owner); err != nil {
		return false
	}
	return !owner.Valid
}

// piDesktopCur is magpie's row as the database has it.
type piDesktopCur struct {
	BaseURL, SecretRef, DefaultModel, APIStyle, AuthKind sql.NullString
	Config                                               string
}

// piDesktopTx is the transaction an edit of PI-Desktop's database runs in,
// with its data folder and machine key.
type piDesktopTx struct {
	ctx context.Context
	tx  *sql.Tx
	dir string
	key []byte
}

// piDesktopEdit runs fn on PI-Desktop's database in dir, in one immediate
// transaction that waits on the host's own writes. A database or key that
// isn't there yet, or one without the columns magpie writes, is left
// alone.
func piDesktopEdit(dir string, fn func(e *piDesktopTx, cur *piDesktopCur, owner sql.NullString) error) error {
	path := filepath.Join(dir, "pi.sqlite")
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return errPIDesktopNoDB
	} else if err != nil {
		return err
	}
	key, err := os.ReadFile(filepath.Join(dir, "secrets", ".machine-key"))
	if errors.Is(err, fs.ErrNotExist) {
		return errPIDesktopNoDB
	} else if err != nil {
		return fmt.Errorf("PI-Desktop's key: %w", err)
	}
	if len(key) != 32 {
		return errors.New("PI-Desktop's key isn't one it reads, so magpie leaves its settings alone")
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
	if err := piDesktopSchema(ctx, db); err != nil {
		return err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("PI-Desktop's settings: %w", err)
	}
	defer tx.Rollback()
	var cur piDesktopCur
	var owner sql.NullString
	c := &cur
	switch err := tx.QueryRowContext(ctx, `SELECT base_url, secret_ref, default_model_id, api_style, auth_kind, config_json, owner_plugin_id FROM providers WHERE id = ?`, piDesktopID).
		Scan(&cur.BaseURL, &cur.SecretRef, &cur.DefaultModel, &cur.APIStyle, &cur.AuthKind, &cur.Config, &owner); {
	case errors.Is(err, sql.ErrNoRows):
		c = nil
	case err != nil:
		return fmt.Errorf("PI-Desktop's settings: %w", err)
	}
	if err := fn(&piDesktopTx{ctx: ctx, tx: tx, dir: dir, key: key}, c, owner); err != nil {
		return err
	}
	return tx.Commit()
}

// piDesktopSchema checks the database has the tables and columns magpie
// writes, as PI-Desktop's host made them.
func piDesktopSchema(ctx context.Context, db *sql.DB) error {
	cols := map[string]bool{}
	rows, err := db.QueryContext(ctx, `SELECT name FROM pragma_table_info('providers')`)
	if err != nil {
		return fmt.Errorf("PI-Desktop's settings: %w", err)
	}
	for rows.Next() {
		var n string
		if rows.Scan(&n) == nil {
			cols[n] = true
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return fmt.Errorf("PI-Desktop's settings: %w", err)
	}
	var meta int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM pragma_table_info('secrets_meta') WHERE name IN ('secret_ref', 'owner_kind', 'owner_id', 'kind', 'backend', 'updated_at')`).Scan(&meta); err != nil {
		return fmt.Errorf("PI-Desktop's settings: %w", err)
	}
	for _, c := range piDesktopColumns {
		if !cols[c] {
			return errors.New("PI-Desktop's settings aren't laid out as magpie knows them, so magpie leaves them alone")
		}
	}
	if meta != 6 {
		return errors.New("PI-Desktop's settings aren't laid out as magpie knows them, so magpie leaves them alone")
	}
	return nil
}

// piDesktopWire is the edit that puts want in as magpie's row: a new one,
// or the one there with magpie's endpoint, key and models over it, its
// name, on/off and the rest of its config_json kept. Nothing is written
// when nothing would change.
func piDesktopWire(want piDesktopRow) func(e *piDesktopTx, cur *piDesktopCur, owner sql.NullString) error {
	return func(e *piDesktopTx, cur *piDesktopCur, owner sql.NullString) error {
		if owner.Valid {
			return errPIDesktopPlugin
		}
		models, err := json.Marshal(want.Models)
		if err != nil {
			return err
		}
		first := sql.NullString{}
		if len(want.Models) > 0 {
			first = sql.NullString{String: want.Models[0].ID, Valid: true}
		}
		if cur != nil && cur.DefaultModel.Valid {
			for _, m := range want.Models {
				if m.ID == cur.DefaultModel.String {
					first = cur.DefaultModel
					break
				}
			}
		}
		config := []byte(`{"models":` + string(models) + `}`)
		if cur != nil && want.KeepPrefix {
			want.BaseURL = piDesktopPrefix(cur.BaseURL.String, want.BaseURL) + want.BaseURL
		}
		if cur != nil {
			raw := []byte(cur.Config)
			if !json.Valid(raw) || !gjson.ParseBytes(raw).IsObject() {
				return errors.New("PI-Desktop's settings for magpie aren't JSON it reads, so magpie leaves them alone")
			}
			merged, err := piDesktopMergeModels(raw, want.Models)
			if err != nil {
				return err
			}
			config = jsonSetKeys(raw, []jsonKV{{"models", merged}})
		}
		keyChanged, err := piDesktopPutKey(e, want.Key)
		if err != nil {
			return err
		}
		now := time.Now().UnixMilli()
		if cur == nil {
			if _, err := e.tx.ExecContext(e.ctx, `INSERT INTO providers (id, name, vendor_key, type, protocol, enabled, base_url, auth_kind, secret_ref, api_style, default_model_id, config_json, created_at, updated_at)
				VALUES (?, 'magpie', 'custom', 'openai_compatible', 'openai_compatible', 1, ?, 'api_key_and_base_url', ?, 'chat_completions', ?, ?, ?, ?)`,
				piDesktopID, want.BaseURL, piDesktopSecretRef, first, string(config), now, now); err != nil {
				return fmt.Errorf("PI-Desktop's settings: %w", err)
			}
		} else if keyChanged || cur.BaseURL.String != want.BaseURL || cur.SecretRef.String != piDesktopSecretRef || cur.DefaultModel != first ||
			cur.APIStyle.String != "chat_completions" || cur.AuthKind.String != "api_key_and_base_url" || !bytes.Equal(config, []byte(cur.Config)) {
			if _, err := e.tx.ExecContext(e.ctx, `UPDATE providers SET base_url = ?, auth_kind = 'api_key_and_base_url', secret_ref = ?, api_style = 'chat_completions', default_model_id = ?, config_json = ?, updated_at = ? WHERE id = ?`,
				want.BaseURL, piDesktopSecretRef, first, string(config), now, piDesktopID); err != nil {
				return fmt.Errorf("PI-Desktop's settings: %w", err)
			}
		}
		if keyChanged || cur == nil {
			if _, err := e.tx.ExecContext(e.ctx, `INSERT INTO secrets_meta (secret_ref, owner_kind, owner_id, kind, backend, updated_at) VALUES (?, 'provider', ?, 'api_key', 'file_fallback', ?)
				ON CONFLICT(secret_ref) DO UPDATE SET updated_at = excluded.updated_at, backend = excluded.backend`, piDesktopSecretRef, piDesktopID, now); err != nil {
				return fmt.Errorf("PI-Desktop's settings: %w", err)
			}
		}
		return nil
	}
}

// piDesktopMergeModels merges want into curConfig's existing models array by
// model id (#10859). Existing per-model JSON objects keep all PI-Desktop and
// user-edited fields (availableForSubagents, supportsDocuments,
// thinkingLevels, defaultThinkingLevel, contextWindowSource, maxTokensSource,
// etc.), only filling missing required fields or zero limits not locked by a
// "*Source":"user" flag. Models no longer served by magpie are dropped, and
// newly served models are appended with magpie's defaults.
func piDesktopMergeModels(curConfig []byte, want []piDesktopModel) ([]byte, error) {
	existing := map[string][]byte{}
	if arr := gjson.GetBytes(curConfig, "models"); arr.IsArray() {
		arr.ForEach(func(_, v gjson.Result) bool {
			if !v.IsObject() {
				return true
			}
			if id := v.Get("id").String(); id != "" {
				if _, seen := existing[id]; !seen {
					existing[id] = []byte(v.Raw)
				}
			}
			return true
		})
	}
	if len(existing) == 0 {
		return json.Marshal(want)
	}
	out := make([]json.RawMessage, 0, len(want))
	for _, m := range want {
		cur, ok := existing[m.ID]
		if !ok {
			b, err := json.Marshal(m)
			if err != nil {
				return nil, err
			}
			out = append(out, b)
			continue
		}
		var set []jsonKV
		if cw := gjson.GetBytes(cur, "contextWindow"); !cw.Exists() || (cw.Int() <= 0 && m.ContextWindow > 0 && gjson.GetBytes(cur, "contextWindowSource").String() != "user") {
			raw, _ := json.Marshal(m.ContextWindow)
			set = append(set, jsonKV{"contextWindow", raw})
		}
		if mt := gjson.GetBytes(cur, "maxTokens"); !mt.Exists() || (mt.Int() <= 0 && m.MaxTokens > 0 && gjson.GetBytes(cur, "maxTokensSource").String() != "user") {
			raw, _ := json.Marshal(m.MaxTokens)
			set = append(set, jsonKV{"maxTokens", raw})
		}
		if !gjson.GetBytes(cur, "thinkingLevels").Exists() {
			raw, _ := json.Marshal(m.ThinkingLevels)
			set = append(set, jsonKV{"thinkingLevels", raw})
		}
		if !gjson.GetBytes(cur, "defaultThinkingLevel").Exists() {
			raw, _ := json.Marshal(m.DefaultThinkingLevel)
			set = append(set, jsonKV{"defaultThinkingLevel", raw})
		}
		if len(set) > 0 {
			cur = jsonSetKeys(cur, set)
		}
		out = append(out, cur)
	}
	return json.Marshal(out)
}

// piDesktopUnwire is the edit that takes magpie's row out, as
// providers.delete does: its key's file and its secrets_meta row with it.
func piDesktopUnwire(e *piDesktopTx, cur *piDesktopCur, owner sql.NullString) error {
	if cur == nil {
		return nil
	}
	if owner.Valid {
		return errPIDesktopPlugin
	}
	if _, err := e.tx.ExecContext(e.ctx, `DELETE FROM secrets_meta WHERE secret_ref = ?`, piDesktopSecretRef); err != nil {
		return fmt.Errorf("PI-Desktop's settings: %w", err)
	}
	if _, err := e.tx.ExecContext(e.ctx, `DELETE FROM providers WHERE id = ?`, piDesktopID); err != nil {
		return fmt.Errorf("PI-Desktop's settings: %w", err)
	}
	if err := os.Remove(piDesktopSecretPath(e.dir, piDesktopSecretRef)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("PI-Desktop's key for magpie: %w", err)
	}
	return nil
}

// piDesktopSecretPath is the file PI-Desktop keeps the secret ref in.
func piDesktopSecretPath(dir, ref string) string {
	h := sha256.Sum256([]byte(ref))
	return filepath.Join(dir, "secrets", hex.EncodeToString(h[:])+".bin")
}

// piDesktopReadSecret is the secret ref of PI-Desktop's in dir under its
// machine key, "" with no file.
func piDesktopReadSecret(dir string, key []byte, ref string) (string, error) {
	raw, err := os.ReadFile(piDesktopSecretPath(dir, ref))
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	} else if err != nil {
		return "", err
	}
	blob, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
	if err != nil || len(blob) < 13 {
		return "", errors.New("PI-Desktop's key for magpie isn't one it reads")
	}
	g, err := piDesktopGCM(key)
	if err != nil {
		return "", err
	}
	plain, err := g.Open(nil, blob[:12], blob[12:], nil)
	if err != nil {
		return "", errors.New("PI-Desktop's key for magpie isn't one it reads")
	}
	return string(plain), nil
}

func piDesktopGCM(key []byte) (cipher.AEAD, error) {
	b, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(b)
}

// piDesktopPutKey writes the key for magpie's row as PI-Desktop's
// SecretStore.set does, through a temp file renamed over the old one, and
// says whether it changed; one that decrypts to it already is left alone.
// A file that doesn't decrypt is written over: it is magpie's row's.
func piDesktopPutKey(e *piDesktopTx, value string) (bool, error) {
	if cur, err := piDesktopReadSecret(e.dir, e.key, piDesktopSecretRef); err == nil && cur == value {
		return false, nil
	}
	g, err := piDesktopGCM(e.key)
	if err != nil {
		return false, err
	}
	nonce := make([]byte, 12)
	if _, err := rand.Read(nonce); err != nil {
		return false, err
	}
	blob := g.Seal(nonce, nonce, []byte(value), nil)
	path := piDesktopSecretPath(e.dir, piDesktopSecretRef)
	f, err := appdir.CreateTemp(filepath.Dir(path), ".magpie-*.tmp")
	if err != nil {
		return false, fmt.Errorf("PI-Desktop's key for magpie: %w", err)
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, err := f.WriteString(base64.StdEncoding.EncodeToString(blob)); err != nil {
		f.Close()
		return false, fmt.Errorf("PI-Desktop's key for magpie: %w", err)
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return false, fmt.Errorf("PI-Desktop's key for magpie: %w", err)
	}
	if err := f.Close(); err != nil {
		return false, fmt.Errorf("PI-Desktop's key for magpie: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return false, fmt.Errorf("PI-Desktop's key for magpie: %w", err)
	}
	return true, nil
}
