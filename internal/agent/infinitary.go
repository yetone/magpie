package agent

// Infinitary (infinitary-labs/infinitary-apps, jinpwng on X) keeps each
// Custom API connection in its own account store, the key beside it, and
// takes one file from outside: a "connection file" in Pi's models.json
// format, chosen in its Settings › Intelligence › Connection file
// (docs/custom-api.md, "Connection file"; src/core/pi/customApiFile.ts and
// customApiFileSource.ts at 5569c4000). It reads the file at launch, on
// choice and whenever the file's folder changes, and never writes it.
//
// So magpie writes a file of its own, <magpie's config>/infinitary/
// models.json, with one connection, providers.magpie, on the gateway's
// /agent/infinitary/v1, which names Infinitary whatever key it sends
// (gateway.AgentPath). Nothing in the file is used until the user chooses
// it there and presses Approve, typing the key in Infinitary's own form:
// the file never carries one (an apiKey is listed as not used), and magpie
// never writes Infinitary's account store or its settings. Once approved,
// Infinitary follows the file: a model magpie adds is checked with the
// saved key and offered, one gone leaves, a new name or price applies at
// once. A changed address pauses the connection until it is approved
// again; Disconnect takes the block out, which pauses it, never deletes it.
//
// What the file can't do: pick the model Infinitary uses. A new task's
// model is routed by its model slots (Settings › Intelligence › Models,
// settings row model-slots) and the first mate's by firstmate-model, both
// in its SQLite settings. They change in its Settings, by the first mate
// on the user's yes, or from a panel granted the change, on the user's own
// click in that panel (docs/ui-plugins.md, "Changing settings"); no file,
// link or policy sets them, so magpie has no field for it. A running
// task's model is switched in Infinitary, which waits for the turn to end
// (docs/task-record.md, "Switching a started task to another model").
//
// The file is held to what Infinitary reads: every model on the provider's
// openai-completions (a model's own api or baseUrl is said to go unused),
// at most infinitaryMaxModels of them (more and the whole connection is
// refused), a window and output limit on each (one left out is asked of
// the user when approving), and no cost where magpie knows none (four
// stated zeros would price the model at nothing).

import (
	"os"
	"path/filepath"
	"runtime"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/gateway"
)

// InfinitaryMaxModels is how many models a connection in Infinitary's
// connection file may list: past it the connection is refused whole
// (MAX_MODELS, src/core/pi/customApiFile.ts).
const InfinitaryMaxModels = 100

// infinitaryWhere is where in Infinitary the file is chosen, in its own
// words (it has no other language).
const infinitaryWhere = "Settings › Intelligence › Connection file"

func infinitary(home, cfg string) *Agent {
	data := infinitaryDir(home, cfg)
	path := infinitaryFile()
	key := "providers." + magpieID
	wired := func() bool { _, ok := edit.GetJSON(path, key); return ok }
	block := func() any { return infinitaryProviderJSON(gateway.URL()) }
	return &Agent{
		ID: "infinitary", Name: "Infinitary", Icon: "infinitary-color",
		Dir: data, Path: path,
		// its data folder once it has run, else its app on a Mac
		detect: func() bool { return isDir(data) || infinitaryApp(home) },
		ChosenIn: func() (string, string) {
			return infinitaryWhere, agentKeyAt("infinitary", gateway.URL())
		},
		ListOnly: true,
		Sync: func() error {
			return syncJSON(path, key, block)
		},
		ListsModels: true,
		Fields: []Field{{
			Key: "provider", Label: "provider",
			Get: func() string {
				if wired() {
					return magpieID
				}
				return ""
			},
			Set: func(v string) error {
				if v == "" {
					if _, err := os.Stat(path); os.IsNotExist(err) {
						return nil
					}
					return edit.DelJSON(path, key)
				}
				if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
					return err
				}
				return edit.SetJSON(path, edit.KV{Path: key, Value: block()})
			},
			Options: func(map[string]string) []Option {
				return []Option{{Value: magpieID, Label: "magpie", Icon: "magpie", Note: "every magpie model in Infinitary, once its connection file is approved there"}}
			},
		}},
	}
}

// infinitaryFile is the connection file magpie writes for Infinitary, in a
// folder of its own: Infinitary watches the file's folder, and magpie's
// own changes with every request.
func infinitaryFile() string {
	return filepath.Join(appdir.Config(), "infinitary", "models.json")
}

// infinitaryDir is Infinitary's data folder, Electron's appData/infinitary
// (src/main/app.ts: "<appData>/infinitary, the person's own saved data").
func infinitaryDir(home, cfg string) string {
	return infinitaryDirOn(runtime.GOOS, home, cfg, appdir.Getenv("APPDATA"))
}

// infinitaryDirOn is infinitaryDir on the system goos, with the
// XDG_CONFIG_HOME folder cfg and %APPDATA% appData.
func infinitaryDirOn(goos, home, cfg, appData string) string {
	switch goos {
	case "darwin":
		return filepath.Join(home, "Library", "Application Support", "infinitary")
	case "windows":
		d := appData
		if d == "" {
			d = filepath.Join(home, "AppData", "Roaming")
		}
		return filepath.Join(d, "infinitary")
	}
	return filepath.Join(cfg, "infinitary")
}

// infinitaryApp reports whether Infinitary.app is where a Mac keeps apps.
func infinitaryApp(home string) bool {
	if runtime.GOOS != "darwin" {
		return false
	}
	for _, d := range macAppFolders(home) {
		if _, err := os.Stat(filepath.Join(d, "Infinitary.app")); err == nil {
			return true
		}
	}
	return false
}

// infinitaryModelKeys are the keys of Pi's model entry Infinitary reads
// from its connection file and magpie has a value for; any other is listed
// there as not used.
var infinitaryModelKeys = []string{"id", "name", "reasoning", "thinkingLevelMap", "input", "cost", "contextWindow", "maxTokens"}

// infinitaryProviderJSON is magpie's connection in Infinitary's connection
// file: Pi's entries (piModelJSON) on the provider's openai-completions,
// the first InfinitaryMaxModels of the models picked for it, each with a
// window and an output limit. No key: Infinitary takes it only typed in.
func infinitaryProviderJSON(gw string) map[string]any {
	ms := []map[string]any{}
	for _, m := range sharedModels("infinitary") {
		if len(ms) == InfinitaryMaxModels {
			break
		}
		ms = append(ms, infinitaryModel(piModelJSON(m, gw, false)))
	}
	return map[string]any{"name": "magpie", "baseUrl": gateway.AgentURL(gw, "infinitary") + "/v1",
		"api": "openai-completions", "models": ms}
}

// infinitaryModel is Pi's model entry e as Infinitary's connection file
// takes it: only the keys it reads, a thinking level map only beside
// reasoning, and a window and output limit that are whole numbers over 0.
func infinitaryModel(e map[string]any) map[string]any {
	out := make(map[string]any, len(infinitaryModelKeys))
	for _, k := range infinitaryModelKeys {
		if v, ok := e[k]; ok {
			out[k] = v
		}
	}
	// a thinking level map is read only beside reasoning: true
	if out["reasoning"] != true {
		delete(out, "thinkingLevelMap")
	}
	// a limit must be a whole number over 0, or the connection is refused
	// whole; one left out is asked of the user on approving
	if n, ok := out["contextWindow"].(int); !ok || n <= 0 {
		out["contextWindow"] = unknownWindow(128000)
	}
	if n, ok := out["maxTokens"].(int); !ok || n <= 0 {
		out["maxTokens"] = min(16384, out["contextWindow"].(int))
	}
	return out
}
