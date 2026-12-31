package agent

// Juggler (juggler.studio, github.com/juggler-ai/juggler; asked for on X)
// is an AI coding workbench for macOS, Windows and Linux: a desktop app
// (juggler-app) and the server it starts beside it (juggler), which does
// the work. Its custom endpoints are accounts in its config folder
// (internal/userpaths: ~/.juggler on macOS and Windows,
// $XDG_CONFIG_HOME/juggler or ~/.config/juggler on Linux,
// $JUGGLER_CONFIG_DIR anywhere), each one an entry of accounts.json
// (cmd/juggler/core/accounts.go) of the type openai-compatible
// (providers/customprovider):
//
//	{"version":1,"accounts":{…,"custom-magpie":{"type":"openai-compatible",
//	  "displayName":"magpie","settings":{"baseURL":"http://127.0.0.1:3425/v1"}}}}
//
// with its key beside it in credentials.json, a flat map of strings, under
// "custom_<id>_api_key" (keySlot). That id and key are the ones Juggler's
// own Add makes for an endpoint named magpie (allocateID: "custom-" and the
// name's slug). An endpoint speaks OpenAI's API only, through openai-go
// at baseURL: its models from baseURL/models, whose context_window it
// reads (limit_discovery.go), chat completions, and the Responses API for
// the GPT models that take it. It sends openai-go's own User-Agent, so the
// key is what names Juggler (agentKeyAt).
//
// Both files are Juggler's to rewrite: it reads and writes each whole,
// owner-only, under a lock file beside it (accounts.lock, credentials.lock,
// gofrs/flock), keeping the keys it doesn't know. magpie takes the same
// locks, in the order Juggler's Add does, and edits each file in place: the
// user's other accounts and keys stay byte for byte, and so does every
// other field of magpie's entry (its name, headers). One of the user's own
// at custom-magpie that pointed elsewhere is kept aside, with its key, and
// put back by Disconnect; one magpie added is taken out with its key. A
// missing accounts.json is made only when Juggler has nothing to move into
// it: its first start moves custom-providers.json, or the one endpoint
// before that (openai_compatible_base_url in credentials.json), into
// accounts.json only while that file isn't there (migrateToAccounts), so
// magpie making it first would lose them.
//
// Juggler's server reads credentials.json again when it changes
// (settings_watcher.go), and an account's settings on every request
// (customprovider.lookup), but which accounts there are only as it starts:
// a running Juggler shows magpie's endpoint after a restart. So the row says
// to restart Juggler, and offers a Restart of Juggler.app on macOS
// (restartApps): quitting the app ends the server it started.

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/filelock"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/jsonread"
)

// jugglerMac is Juggler's macOS bundle (v0.8.5's Info.plist:
// studio.juggler.juggler, executable juggler-app); its server runs from
// Contents/Helpers/JugglerServer.app/Contents/MacOS/juggler.
var jugglerMac = desktopApp{id: "studio.juggler.juggler", names: []string{"Juggler.app"}}

// jugglerProc is Juggler's processes: the app (juggler-app) and its server
// (juggler, and the session children it starts from the same executable),
// on macOS inside Juggler.app, on Linux beside each other in the folder the
// tarball was unpacked to.
var jugglerProc = []string{`(^|/)juggler(-app)?( |$)`}

// jugglerAccount is the id of magpie's account, as Juggler's Add names an
// endpoint called magpie, and jugglerKey the credential it keeps its key
// under (customprovider.keySlot).
const (
	jugglerAccount = "custom-magpie"
	jugglerKey     = "custom_magpie_api_key"
	jugglerType    = "openai-compatible"
)

var noticeJuggler = newNotice("If Juggler is open, restart it to see magpie's models in its model picker.")

// errJugglerUnknown is an accounts.json or credentials.json magpie can't
// read as Juggler writes it, or one from a newer format than version 1.
var errJugglerUnknown = errors.New("Juggler's accounts aren't laid out as magpie knows them, so magpie leaves them alone")

// errJugglerMove is a change asked for before Juggler moved its older
// custom endpoints into accounts.json.
var errJugglerMove = errors.New("Juggler hasn't moved its custom endpoints into its accounts yet: open Juggler once, then try again")

// jugglerDir is Juggler's config folder (userpaths.ConfigDir): an
// absolute $JUGGLER_CONFIG_DIR, else ~/.juggler on macOS and Windows and
// juggler in the XDG config folder (cfg) elsewhere.
func jugglerDir(home, cfg string) string {
	if d := strings.TrimSpace(appdir.Getenv("JUGGLER_CONFIG_DIR")); filepath.IsAbs(d) {
		return d
	}
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		return filepath.Join(home, ".juggler")
	}
	return filepath.Join(cfg, "juggler")
}

func juggler(home, cfg string) *Agent {
	dir := jugglerDir(home, cfg)
	j := jugglerFiles{dir: dir}
	path := j.accounts()
	return &Agent{
		ID: "juggler", Name: "Juggler", Icon: "juggler",
		Dir: dir, Path: path,
		// installed on a Mac, a Juggler that has run here, or one holding
		// magpie's account still, which a Disconnect then takes out
		detect: func() bool {
			return runtime.GOOS == "darwin" && macBundle(jugglerMac) || isDir(dir) || j.wired(gateway.URL())
		},
		Notice: func() string {
			if j.wired(gateway.URL()) && Running(jugglerProc...) {
				return noticeJuggler.String()
			}
			return ""
		},
		Sync: func() error {
			gw := gateway.URL()
			if !j.wired(gw) {
				return nil
			}
			return j.connect(gw)
		},
		ListsModels: true,
		Fields: []Field{{
			Key: "provider", Label: "provider", Wire: true,
			Get: func() string {
				if j.wired(gateway.URL()) {
					return magpieID
				}
				return ""
			},
			Set: func(v string) error {
				if v == "" {
					return j.disconnect(gateway.URL())
				}
				return j.connect(gateway.URL())
			},
			Options: func(map[string]string) []Option {
				return []Option{{Value: magpieID, Label: "magpie", Icon: "magpie", Note: "every magpie model in Juggler's model picker"}}
			},
		}},
	}
}

// jugglerFiles are Juggler's files in its config folder dir.
type jugglerFiles struct{ dir string }

func (j jugglerFiles) accounts() string { return filepath.Join(j.dir, "accounts.json") }
func (j jugglerFiles) creds() string    { return filepath.Join(j.dir, "credentials.json") }

// stash keys: magpie's entry as the user had it, the key it had, and a
// mark that magpie added the entry
func (j jugglerFiles) keys() (entry, key, added string) {
	p := "juggler:" + j.accounts() + ":"
	return p + "entry", p + "key", p + "added"
}

// jugglerBase is the baseURL of magpie's account for a gateway at gw: its
// /v1, where openai-go adds models and chat/completions.
func jugglerBase(gw string) string { return strings.TrimRight(gw, "/") + "/v1" }

// baseIs says the entry's baseURL is base, as Juggler reads it (trimmed,
// a trailing / dropped: liveBaseURL).
func jugglerBaseIs(entry gjson.Result, base string) bool {
	b := strings.TrimRight(strings.TrimSpace(entry.Get("settings.baseURL").String()), "/")
	return b == strings.TrimRight(base, "/")
}

// wired says magpie's account is in accounts.json: one at the gateway, or
// one magpie wrote, at an address the gateway had before.
func (j jugglerFiles) wired(gw string) bool {
	doc, _, err := jugglerReadAccounts(j.accounts())
	if err != nil {
		return false
	}
	e := gjson.Get(doc, "accounts."+jugglerAccount)
	if !e.IsObject() || e.Get("type").String() != jugglerType {
		return false
	}
	if jugglerBaseIs(e, jugglerBase(gw)) {
		return true
	}
	ke, kk, ka := j.keys()
	return len(peek(ke, kk, ka)) > 0
}

// legacy says Juggler has custom endpoints of an older build to move into
// an accounts.json it hasn't made yet: custom-providers.json, or the one
// endpoint's base URL among its credentials (migrateToAccounts).
func (j jugglerFiles) legacy() bool {
	if _, err := os.Stat(filepath.Join(j.dir, "custom-providers.json")); !errors.Is(err, fs.ErrNotExist) {
		return true
	}
	creds, _, err := jugglerReadCreds(j.creds())
	return err != nil || strings.TrimSpace(gjson.Get(creds, "openai_compatible_base_url").String()) != ""
}

// jugglerLocked runs fn holding Juggler's lock file name.lock in dir, the
// one its own writers of name.json hold (core.withFileLock).
func jugglerLocked(dir, name string, fn func() error) error {
	unlock, _ := filelock.Lock(filepath.Join(dir, name+".lock"), filelock.Wait)
	defer unlock()
	return fn()
}

// jugglerReadAccounts is accounts.json at path ("" and false when it isn't
// there), an error when it isn't a document of Juggler's format 1.
func jugglerReadAccounts(path string) (string, bool, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", false, nil
	} else if err != nil {
		return "", true, err
	}
	doc := gjson.ParseBytes(b)
	if !json.Valid(b) || !doc.IsObject() || doc.Get("version").Int() > 1 {
		return "", true, errJugglerUnknown
	}
	if a := doc.Get("accounts"); a.Exists() && a.Type != gjson.Null && !a.IsObject() {
		return "", true, errJugglerUnknown
	}
	return string(b), true, nil
}

// jugglerReadCreds is credentials.json at path ("" and false when it isn't
// there), an error when it isn't a JSON object of strings.
func jugglerReadCreds(path string) (string, bool, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", false, nil
	} else if err != nil {
		return "", true, err
	}
	var m map[string]string
	if len(strings.TrimSpace(string(b))) == 0 {
		return "", true, nil
	}
	if json.Unmarshal(b, &m) != nil {
		return "", true, errJugglerUnknown
	}
	return string(b), true, nil
}

// jugglerMake makes path owner-only holding body, as Juggler makes its
// files, when it isn't there.
func jugglerMake(path, body string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if errors.Is(err, fs.ErrExist) {
		return nil
	} else if err != nil {
		return err
	}
	_, err = f.WriteString(body)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// setKey puts v ("" takes it out) as magpie's account's key in
// credentials.json, under Juggler's lock, writing nothing when it is so.
func (j jugglerFiles) setKey(v string) error {
	return jugglerLocked(j.dir, "credentials", func() error {
		doc, had, err := jugglerReadCreds(j.creds())
		if err != nil {
			return err
		}
		cur := gjson.Get(doc, jugglerKey)
		switch {
		case v == "" && !cur.Exists():
			return nil
		case v == "":
			return edit.DelJSON(j.creds(), jugglerKey)
		case cur.Exists() && cur.String() == v:
			return nil
		}
		if !had {
			if err := jugglerMake(j.creds(), "{}\n"); err != nil {
				return err
			}
		}
		return edit.SetJSON(j.creds(), edit.KV{Path: jugglerKey, Value: v})
	})
}

// connect puts magpie's account at the gateway gw in accounts.json, its
// key first, as Juggler's Add does, so the account is never there without
// it.
func (j jugglerFiles) connect(gw string) error {
	base, key := jugglerBase(gw), agentKeyAt("juggler", gw)
	if err := os.MkdirAll(j.dir, 0o700); err != nil {
		return err
	}
	ke, kk, ka := j.keys()
	return jugglerLocked(j.dir, "accounts", func() error {
		doc, had, err := jugglerReadAccounts(j.accounts())
		if err != nil {
			return err
		}
		if !had && j.legacy() {
			return errJugglerMove
		}
		creds, _, err := jugglerReadCreds(j.creds())
		if err != nil {
			return err
		}
		e := gjson.Get(doc, "accounts."+jugglerAccount)
		theirKey := gjson.Get(creds, jugglerKey).String()
		// what the user had is kept before magpie writes over it, and only
		// the first time: one magpie wrote is no value of theirs
		if len(peek(ke, kk, ka)) == 0 {
			switch {
			case !e.Exists():
				stash(map[string]string{ka: "1"})
			case e.Get("type").String() != jugglerType || !jugglerBaseIs(e, base) || theirKey != key:
				stash(map[string]string{ke: e.Raw, kk: theirKey})
			}
		}
		if err := j.setKey(key); err != nil {
			return err
		}
		if !had {
			if err := jugglerMake(j.accounts(), "{\n  \"version\": 1\n}\n"); err != nil {
				return err
			}
		}
		at := "accounts." + jugglerAccount
		if !e.IsObject() {
			return edit.SetJSON(j.accounts(), edit.KV{Path: at, Value: map[string]any{
				"type": jugglerType, "displayName": "magpie", "settings": map[string]any{"baseURL": base},
			}})
		}
		var kvs []edit.KV
		if e.Get("type").String() != jugglerType {
			kvs = append(kvs, edit.KV{Path: at + ".type", Value: jugglerType})
		}
		if !jugglerBaseIs(e, base) {
			kvs = append(kvs, edit.KV{Path: at + ".settings.baseURL", Value: base})
		}
		if len(kvs) == 0 {
			return nil
		}
		return edit.SetJSON(j.accounts(), kvs...)
	})
}

// disconnect takes magpie's account out of accounts.json, and then its
// key, or puts back the user's own that magpie wrote over.
func (j jugglerFiles) disconnect(gw string) error {
	ke, kk, ka := j.keys()
	err := jugglerLocked(j.dir, "accounts", func() error {
		doc, had, err := jugglerReadAccounts(j.accounts())
		if err != nil {
			return err
		}
		was := peek(ke, kk)
		at := "accounts." + jugglerAccount
		if e := gjson.Get(doc, at); had && e.Exists() {
			if raw := was[ke]; raw != "" && jsonread.Valid(raw) && gjson.Parse(raw).IsObject() {
				err = edit.SetJSON(j.accounts(), edit.KV{Path: at, Value: json.RawMessage(raw)})
			} else {
				err = edit.DelJSON(j.accounts(), at)
			}
			if err != nil {
				return err
			}
		}
		if was[ke] != "" {
			return j.setKey(was[kk])
		}
		// the key magpie wrote; one of the user's own (another gateway's
		// key) goes with the account it was for too
		creds, _, err := jugglerReadCreds(j.creds())
		if err != nil {
			return err
		}
		if gjson.Get(creds, jugglerKey).Exists() && (had || gjson.Get(creds, jugglerKey).String() == agentKeyAt("juggler", gw)) {
			return j.setKey("")
		}
		return nil
	})
	if err == nil {
		forget(ke, kk, ka)
	}
	return err
}

// jugglerPart is whether magpie's account is in accounts.json at path, as
// a running Juggler read it when it started: what a Restart is offered for
// when it changes (appReads). The account's address it reads again on each
// request (customprovider.lookup), and its key when credentials.json
// changes, so neither is part of it.
func jugglerPart(path string) string {
	doc, _, _ := jugglerReadAccounts(path)
	return gjson.Get(doc, "accounts."+jugglerAccount+".type").String()
}
