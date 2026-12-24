package agent

// NextAI Translator (github.com/nextai-translator/nextai-translator, the
// desktop app; v0.6.82 read) is a Tauri app for macOS, Windows and Linux
// that translates, polishes and summarises with a model of the user's. Its
// settings are one flat JSON object, config.json in its config folder
// (src-tauri/src/config.rs: "xyz.yetone.apps.openai-translator" under
// Tauri's BaseDirectory::Config, so ~/Library/Application Support on
// macOS, %APPDATA% on Windows, $XDG_CONFIG_HOME or ~/.config on Linux),
// which its webview reads and writes whole. Its OpenAI engine
// (src/common/engines/openai.ts) reads:
//
//	{"provider":"OpenAI","apiURL":"http://127.0.0.1:3425",
//	 "apiURLPath":"/v1/chat/completions","apiKeys":"<key>",
//	 "apiModel":"deepseek/deepseek-v4-pro"}
//
// It asks apiURL+apiURLPath for chat completions (the Responses API only
// for OpenAI's own address or a path ending /responses), sends one of
// apiKeys (split at commas) as a Bearer key, and lists its model picker
// from apiURL's /v1/models, each model by its id. apiModel "__custom__"
// takes customModelName instead. It sends a User-Agent of another app's,
// so the key is what names NextAI Translator to the gateway (agentKeyAt).
//
// magpie writes those five keys, after keeping what the user had in them
// aside (nextaiWas), and Disconnect puts each back as it was written, or
// takes out one the user didn't have; a config.json magpie made goes
// again once nothing else is in it. Every other setting stays byte for
// byte. A folder of an older build's name (xyz.yetone.apps.nextai-
// translator) is renamed to the current one at NextAI's next start only
// while the current one isn't there, so magpie never makes the folder
// then: the user's settings would be left behind in the old one.
//
// NextAI reads config.json as it starts and keeps it, and writes the whole
// of what it holds back on its next settings save, so an open NextAI
// would put the user's old settings back over magpie's: the row says to
// restart it, and offers a Restart of NextAI Translator.app on macOS
// (restartApps).

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/gateway"
)

const nextaiID = "nextai-translator"

// nextaiMac is NextAI Translator's macOS bundle (v0.6.82's Info.plist:
// xyz.yetone.apps.openai-translator, executable app).
var nextaiMac = desktopApp{id: "xyz.yetone.apps.openai-translator", names: []string{"NextAI Translator.app"}}

// nextaiProc is NextAI's process: app inside NextAI Translator.app on
// macOS, and the deb's /usr/bin/app, which its desktop entry starts as
// "app" alone, on Linux.
var nextaiProc = []string{`NextAI Translator\.app/Contents/MacOS/app( |$)`, `^(/usr/bin/)?app$`}

// nextaiKeys are the settings magpie writes; nextaiOpenAI the engine they
// are for.
var nextaiKeys = []string{"provider", "apiURL", "apiURLPath", "apiKeys", "apiModel"}

const (
	nextaiOpenAI = "OpenAI"
	nextaiPath   = "/v1/chat/completions"
	nextaiCustom = "__custom__"
)

var noticeNextAI = newNotice("If NextAI Translator is open, restart it to use magpie's models.")

// errNextAIMove is a change asked for while NextAI's settings are still
// in the folder of its older name, which it moves only at its next start.
var errNextAIMove = errors.New("NextAI Translator hasn't moved its settings to its new folder yet: open NextAI Translator once, then try again")

// nextaiDirs are NextAI's config folder and the one of its older name.
func nextaiDirs(home, cfg string) (dir, old string) {
	base := cfg
	switch runtime.GOOS {
	case "darwin":
		base = filepath.Join(home, "Library", "Application Support")
	case "windows":
		base = appdir.Getenv("APPDATA")
		if base == "" {
			base = filepath.Join(home, "AppData", "Roaming")
		}
	}
	return filepath.Join(base, "xyz.yetone.apps.openai-translator"), filepath.Join(base, "xyz.yetone.apps.nextai-translator")
}

// nextaiWas is what the user had in nextaiKeys, as written, for the stash:
// a JSON object of the keys there were.
func nextaiWas(path string) string {
	was := map[string]json.RawMessage{}
	for _, k := range nextaiKeys {
		if r, ok := edit.GetJSONRaw(path, k); ok {
			was[k] = json.RawMessage(r)
		}
	}
	b, _ := json.Marshal(was)
	return string(b)
}

func nextai(home, cfg string) *Agent {
	dir, old := nextaiDirs(home, cfg)
	path := filepath.Join(dir, "config.json")
	keyWas := "nextai:" + path + ":was"
	// keyNew marks a config.json magpie made
	keyNew := "nextai:" + path + ":new"
	get := func(k string) (string, bool) { return edit.GetJSON(path, k) }
	// modelIn is the model file has: the config, or a change being made to
	// it (edit.Once)
	modelIn := func(file string) string {
		m, _ := edit.GetJSON(file, "apiModel")
		if m == nextaiCustom {
			m, _ = edit.GetJSON(file, "customModelName")
		}
		return m
	}
	model := func() string { return modelIn(path) }
	// on: magpie wrote the settings and NextAI is still on the OpenAI
	// engine they are for. A model of the user's own that is spelled as
	// one of magpie's (an OpenRouter "vendor/model") is theirs otherwise.
	on := func() bool {
		if len(peek(keyWas)) == 0 {
			return false
		}
		p, _ := get("provider")
		return p == nextaiOpenAI
	}
	connect := func(v string) error {
		if isDir(old) && !isDir(dir) {
			return errNextAIMove
		}
		if len(peek(keyWas)) == 0 {
			kv := map[string]string{keyWas: nextaiWas(path)}
			forget(keyNew)
			if !isFile(path) {
				kv[keyNew] = "1"
			}
			stash(kv)
		}
		gw := gateway.URL()
		return edit.SetJSON(path,
			edit.KV{Path: "provider", Value: nextaiOpenAI},
			edit.KV{Path: "apiURL", Value: gw},
			edit.KV{Path: "apiURLPath", Value: nextaiPath},
			edit.KV{Path: "apiKeys", Value: agentKeyAt(nextaiID, gw)},
			edit.KV{Path: "apiModel", Value: v},
		)
	}
	// restore puts back what the user had, then v as the model when it
	// is one; the stash goes once that is written
	restore := func(v string, held map[string]string) error {
		var was map[string]json.RawMessage
		if err := json.Unmarshal([]byte(held[keyWas]), &was); err != nil {
			return err
		}
		var set []edit.KV
		var del []string
		for _, k := range nextaiKeys {
			if r, ok := was[k]; ok {
				set = append(set, edit.KV{Path: k, Value: r})
			} else {
				del = append(del, k)
			}
		}
		had := isFile(path)
		if err := edit.Once(path, func(file string) error {
			if had {
				if len(set) > 0 {
					if err := edit.SetJSON(file, set...); err != nil {
						return err
					}
				}
				if err := edit.DelJSON(file, del...); err != nil {
					return err
				}
			}
			if v != "" && v != modelIn(file) {
				if err := edit.SetJSON(file, edit.KV{Path: "apiModel", Value: v}); err != nil {
					return err
				}
			}
			if held[keyNew] != "" {
				if raw, err := edit.Read(file); err == nil && len(gjson.ParseBytes(raw).Map()) == 0 {
					return edit.Remove(file)
				}
			}
			return nil
		}); err != nil {
			return err
		}
		forgetValues(held)
		return nil
	}
	return atomic(&Agent{
		ID: nextaiID, Name: "NextAI Translator", Icon: "nextai-translator",
		Aliases: []string{"nextai", "openai-translator"}, NoNames: true,
		Spelled: func(string) bool { return on() },
		Dir:     dir, Path: path,
		// installed on a Mac, a NextAI that has run here, or one still on
		// magpie's settings, which a Disconnect then puts back
		detect: func() bool {
			return runtime.GOOS == "darwin" && macBundle(nextaiMac) || isDir(dir) || isDir(old) || on()
		},
		Notice: func() string {
			if on() && Running(nextaiProc...) {
				return noticeNextAI.String()
			}
			return ""
		},
		Check: func() string {
			if !on() {
				return ""
			}
			gw := gateway.URL()
			return wiringOff("NextAI Translator", path, get, "apiURL", gw, "apiKeys", agentKeyAt(nextaiID, gw))
		},
		// the gateway's address or key moved: follow it while a model of
		// magpie's is picked, and write nothing when nothing moved
		Sync: func() error {
			if !on() || !isMagpie(model()) {
				return nil
			}
			gw := gateway.URL()
			key := agentKeyAt(nextaiID, gw)
			var set []edit.KV
			if u, _ := get("apiURL"); u != gw && !(u != "" && reachesMagpie(u, gw)) {
				set = append(set, edit.KV{Path: "apiURL", Value: gw})
			}
			if p, _ := get("apiURLPath"); p != nextaiPath {
				set = append(set, edit.KV{Path: "apiURLPath", Value: nextaiPath})
			}
			if k, _ := get("apiKeys"); !keyHolds(k, key) {
				set = append(set, edit.KV{Path: "apiKeys", Value: key})
			}
			if len(set) == 0 {
				return nil
			}
			return edit.SetJSON(path, set...)
		},
		Fields: []Field{{
			Key: "model", Label: "model",
			Get: model,
			Set: func(v string) error {
				if isMagpie(v) {
					return connect(v)
				}
				if held := peek(keyWas, keyNew); held[keyWas] != "" {
					return restore(v, held)
				}
				if v == "" {
					if !isFile(path) {
						return nil
					}
					return edit.DelJSON(path, "apiModel")
				}
				return edit.SetJSON(path, edit.KV{Path: "apiModel", Value: v})
			},
			Options: func(cur map[string]string) []Option {
				var own []Option
				if c := cur["model"]; c != "" && !(on() && isMagpie(c)) {
					own = append(own, Option{Value: c, Icon: modelIcon("", c)})
				}
				return withVia(group("NextAI Translator", own), nextaiID, "")
			},
		}},
	}, path)
}

// nextaiPart is what a running NextAI took from config.json as it
// started: its engine and where and how it asks it.
func nextaiPart(path string) string {
	var b strings.Builder
	for _, k := range nextaiKeys {
		v, _ := edit.GetJSON(path, k)
		b.WriteString(v)
		b.WriteByte(0)
	}
	return b.String()
}
