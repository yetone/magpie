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
// The key typed there is one made for it alone, long and random
// (gateway.AppKey). Infinitary throws away a whole reply that has its
// connection's key in it anywhere, and the word given before,
// magpie-infinitary, turns up in ordinary paths (#11235).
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
// The file is held to what Infinitary reads: every model on the
// provider's api (a model's own api or baseUrl is said to go unused), at
// most infinitaryMaxModels of them (more and the whole connection is
// refused), a window and output limit on each (one left out is asked of
// the user when approving), and no cost where magpie knows none (four
// stated zeros would price the model at nothing).
//
// The api is picked in the row's Protocol (Arobotmaster, #9814: one
// computer's Infinitary passed its GPT-6.3 Astra check on Responses, the
// others on Chat): each of the three Infinitary takes for a connection
// (customProtocolSchema, src/shared/customApi.ts), the gateway serving
// every model on each. Unpicked it is openai-completions, as before. The
// pick is kept in magpie's stash, so every sync writes it again; a changed
// api pauses the connection in Infinitary until it is approved again.

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"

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
	wired := func() bool { return edit.HasJSON(path, key) }
	block := func() any { return infinitaryProviderJSON(gateway.URL()) }
	return &Agent{
		ID: "infinitary", Name: "Infinitary", Icon: "infinitary-color",
		Dir: data, Path: path,
		// its data folder once it has run, else its app on a Mac
		detect:   func() bool { return isDir(data) || infinitaryApp(home) },
		ChosenIn: func() Chosen { return chosenIn("infinitary", "Infinitary", infinitaryWhere) },
		// the key made for it ends with the user's own Disconnect; its
		// next one is new, and pasted when it is approved again
		Left:     func() error { return gateway.DropAppKey("infinitary") },
		ListOnly: true,
		Sync: func() error {
			return syncJSON(path, key, block)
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
		}, infinitaryProtocolField(func() error {
			// the file as it is, or none: the pick waits for Connect
			if !wired() {
				return nil
			}
			return edit.SetJSON(path, edit.KV{Path: key, Value: block()})
		})},
	}
}

// infinitaryProtocols are the APIs Infinitary's connection file takes for
// a connection (customProtocolSchema, src/shared/customApi.ts), Chat first,
// the one magpie wrote before there was a pick.
var infinitaryProtocols = []string{openCodeChat, openCodeResponses, openCodeMessages}

// infinitaryProtocolKey is where the stash keeps the protocol picked for
// Infinitary, none for Chat.
const infinitaryProtocolKey = "infinitary.protocol"

// infinitaryPick is the protocol picked for Infinitary, as the row has it:
// "" for Chat, the one before there was a pick, so a listing leaves the
// row out until another is picked.
func infinitaryPick() string {
	if v := stashShared()[infinitaryProtocolKey]; v != openCodeChat && slices.Contains(infinitaryProtocols, v) {
		return v
	}
	return ""
}

// infinitaryProtocol is the api magpie's connection in Infinitary's file is
// on: the one picked, else Chat.
func infinitaryProtocol() string {
	if v := infinitaryPick(); v != "" {
		return v
	}
	return openCodeChat
}

// infinitaryProtocolField is Infinitary's Protocol row; write rewrites
// magpie's connection on the pick, where the file has it.
func infinitaryProtocolField(write func() error) Field {
	return Field{
		Key: "protocol", Label: "protocol", Quiet: true,
		Get: infinitaryPick,
		Set: func(v string) error {
			if v == openCodeChat {
				v = ""
			}
			if v != "" && !slices.Contains(infinitaryProtocols, v) {
				return fmt.Errorf("protocol is %s, %s or %s, not %q", openCodeChat, openCodeResponses, openCodeMessages, v)
			}
			if v == infinitaryPick() {
				return nil
			}
			stash(map[string]string{infinitaryProtocolKey: v})
			return write()
		},
		Options: func(map[string]string) []Option {
			// Chat is "", as the row has it unpicked
			out := []Option{{Value: "", Label: piProtocolNames[openCodeChat], Note: openCodeChat}}
			for _, p := range infinitaryProtocols[1:] {
				out = append(out, Option{Value: p, Label: piProtocolNames[p], Note: p})
			}
			return out
		},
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
// there as not used. compat is held to infinitaryCompat.
var infinitaryModelKeys = []string{"id", "name", "reasoning", "thinkingLevelMap", "input", "cost", "contextWindow", "maxTokens"}

// infinitaryCompat are the keys of a model's compat Infinitary reads, and
// only beside reasoning: true (REASONING_COMPAT, src/core/pi/
// customApiFile.ts); magpie writes one: forceAdaptiveThinking, which Pi's
// entry has on Messages for a model that thinks only adaptively (piModelOn).
// Any other, Responses' supportsStrictMode included, it lists as not used.
var infinitaryCompat = []string{"forceAdaptiveThinking"}

// infinitaryProviderJSON is magpie's connection in Infinitary's connection
// file: Pi's entries (piModelOn) on the protocol picked
// (infinitaryProtocol), the first InfinitaryMaxModels of the models picked
// for it, each with a window and an output limit. No key: Infinitary takes
// it only typed in.
func infinitaryProviderJSON(gw string) map[string]any {
	api := infinitaryProtocol()
	// on Chat each entry is as it was before there was a pick
	on := api
	if on == openCodeChat {
		on = ""
	}
	ms := []map[string]any{}
	for _, m := range sharedModels("infinitary") {
		if len(ms) == InfinitaryMaxModels {
			break
		}
		ms = append(ms, infinitaryModel(piModelOn(m, gw, false, on), api))
	}
	return map[string]any{"name": "magpie", "baseUrl": keyedAgentURL(gw, "infinitary") + "/v1",
		"api": api, "models": ms}
}

// infinitaryModel is Pi's model entry e as Infinitary's connection file
// takes it on api: only the keys it reads, a thinking level map and compat
// only beside reasoning, a window and output limit that are whole numbers
// over 0, and the prompt cache (infinitaryCache).
func infinitaryModel(e map[string]any, api string) map[string]any {
	out := make(map[string]any, len(infinitaryModelKeys)+1)
	for _, k := range infinitaryModelKeys {
		if v, ok := e[k]; ok {
			out[k] = v
		}
	}
	// a level map with no level the model takes makes Infinitary read the
	// model as one that doesn't reason (withHonestReasoning, src/core/pi/
	// modelRuntime.ts), and a file that says it reasons but doesn't is
	// refused, the whole connection with it, on Approve
	// (customStatedCapabilities): with no map Pi offers its own levels,
	// which the gateway fits to the model
	if lv, ok := out["thinkingLevelMap"].(map[string]any); ok && !slices.ContainsFunc(slices.Collect(maps.Values(lv)), func(v any) bool { _, ok := v.(string); return ok }) {
		delete(out, "thinkingLevelMap")
	}
	// a thinking level map and compat are read only beside reasoning: true
	if out["reasoning"] != true {
		delete(out, "thinkingLevelMap")
	} else if c, ok := e["compat"].(map[string]any); ok {
		kept := map[string]any{}
		for _, k := range infinitaryCompat {
			if v, ok := c[k]; ok {
				kept[k] = v
			}
		}
		if len(kept) > 0 {
			out["compat"] = kept
		}
	}
	// a limit must be a whole number over 0, or the connection is refused
	// whole; one left out is asked of the user on approving
	if n, ok := out["contextWindow"].(int); !ok || n <= 0 {
		out["contextWindow"] = unknownWindow(128000)
	}
	if n, ok := out["maxTokens"].(int); !ok || n <= 0 {
		out["maxTokens"] = min(16384, out["contextWindow"].(int))
	}
	if c := infinitaryCache(api, out["reasoning"] == true); c != "" {
		out["infinitary"] = map[string]any{"cacheRetention": c}
	}
	return out
}

// infinitaryCache is the cacheRetention a model on api is given in the
// file (#10853, Arobotmaster): "short" wherever Infinitary takes it for a
// model with no reasoningProfile, else "" for its own default, none. It
// takes short on Messages for any model, and on Responses for one the file
// says reasons (customUnprofiledRetentions, src/shared/customApi.ts;
// customStatedCapabilities, src/core/pi/customApiModels.ts, at
// v0.8.20-alpha.235); on Chat, and on Responses for a model that doesn't
// reason, it refuses short, and the whole connection with it, on Approve.
// Long needs a profile on any api. On Responses short has pi-ai send the
// session's id as prompt_cache_key, which the gateway passes on, to a
// relay of any api and a ChatGPT sign-in, and keeps the conversation on
// one account by; on Messages it was the default already (cache_control).
//
// What the file doesn't say, though Infinitary reads it: a
// reasoningProfile, a model of Pi's catalog to take reasoning and cache
// settings from. Its ids are that computer's catalog's (bundled with its
// Infinitary, updated from pi.dev), which magpie can't read; one it lacks
// on the api refuses the whole connection on Approve, or drops the model
// on a later change, and one it has replaces the levels magpie wrote with
// the vendor's. compat.supportsMidConvoEffort: pi-ai then sends a level
// change as configuration_update items, which the gateway passes to a
// ChatGPT sign-in as they are, and pi-ai says a ChatGPT sign-in refuses
// them. compat.maxTokensField: Infinitary sends Chat's max_tokens
// already, and the gateway reads either name and sends the one each
// upstream takes.
func infinitaryCache(api string, reasons bool) string {
	if api == openCodeMessages || api == openCodeResponses && reasons {
		return "short"
	}
	return ""
}
