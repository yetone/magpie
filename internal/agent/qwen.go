package agent

// Qwen Code (`qwen`, QwenLM/qwen-code, a Gemini CLI fork) keeps its
// settings in ~/.qwen/settings.json ($QWEN_HOME when set). 0.x reads the
// models of the user's own from the modelProviders.<protocol> arrays,
// each {baseUrl, envKey, id, name}: id is the model asked for, name what
// its /model picker shows, and envKey names a variable in the same
// file's env object (or ~/.qwen/.env) with the key. The model sessions
// start on is settings.model {name, baseUrl}, baseUrl telling two entries
// of one id apart, and security.auth.selectedType "openai" skips the
// /auth prompt on start.
//
// 1.x (v1.0.0-preview.1 on) reads them from a top-level providers object
// instead, each member {baseUrl, apiKey, model, models}: apiKey is the
// key itself (packages/core/src/provider/custom/parser.ts takes a
// ${VAR} left in it for an unresolved reference and refuses the whole
// provider), models[] is the catalog, each {model, displayName,
// contextWindow}, and model is the provider's default, a bare id of the
// catalog's (one keyed magpie/<wire id> there is a model it doesn't have,
// which preview.2 lists as magpie/magpie/<wire id>). A model name is
// keyed <provider-id>/<model-id>, split at the first "/": model.name is
// magpie/<wire id> (0.x matched a bare entry id, so 1.x read magpie's
// bare wire id as provider <its first part>, which has no member, and
// /model showed none of magpie's: #6867). Its requests carry Bun's
// User-Agent and nothing of Qwen Code's, so the member's key is the one
// naming qwen (agentKeyAt), by which the gateway tells whose they are.
// security.auth.selectedType "openai" is still its provider-backed auth
// type. 1.x has no compact share setting (0.x's
// context.autoCompactThreshold), so magpie writes none there.
//
// Which form to write is the CLI's version: the qwen on PATH, else 1.x's
// native install (qwenCLIVersion), or a distro's own (wslKinds asks it).
// A 1.x one (qwenOneX) gets providers.magpie, a 0.x one
// modelProviders.openai as before. A version magpie cannot learn is taken
// for 1.x when the file has a providers object (0.x's schema has none,
// and providers.magpie is magpie's own wiring, which keeps a wired 1.x on
// 1.x when its CLI has left the PATH), else for 0.x, as fx takes an
// unknown version for an older fx. Sync rewires magpie's 0.x wiring in
// 1.x's shape once the CLI is 1.x.
//
// magpie appends one entry per catalog model — modelProviders.openai in
// 0.x, providers.magpie's models in 1.x — the wire id the gateway takes
// ("<provider>/<model>") and the name "magpie/<provider>/<model>", every
// one on the same env key of its own, which is how an entry of magpie's
// is told from the user's, and points settings.model and
// security.auth.selectedType at a pick. The key itself lives in the
// settings' env object (0.x); 1.x's member carries it straight, and is
// magpie's by its name and its key or the gateway's address. A
// shell-exported or ~/.qwen/.env variable of the same name would win
// over the env object's, which the qwen-specific name makes unlikely.
// The user's entries stay as they were and in front, so their own ids
// don't move, and the default, auth type and any key of theirs they had
// are stashed and put back when magpie steps out. A wiring of magpie's
// older self — 0.x's entries, key and model.baseUrl in a file a 1.x qwen
// now reads — goes whenever magpie next wires the file, either way.

import (
	"encoding/json"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/tidwall/gjson"
	"github.com/tidwall/jsonc"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/settings"
)

const (
	qwenModels  = "modelProviders.openai"
	qwenModel   = "model.name"
	qwenModelAt = "model.baseUrl"
	qwenAuth    = "security.auth.selectedType"
	qwenEnv     = "env." + qwenEnvKey
	// qwenCompactPct is the share of a model's window Qwen Code compacts
	// at, a fraction over 0 and at most 1 (0.21.9's computeThresholds:
	// the smaller of it times contextWindowSize and the window less what
	// a summary needs; 0.85 when unset). One setting for every model.
	qwenCompactPct = "context.autoCompactThreshold"
	// qwenProviders is the top-level object Qwen Code 1.x reads its
	// custom providers from, where 0.x read modelProviders; magpie's own
	// is the member named magpieID.
	qwenProviders = "providers"
	// qwenEnvKey names the variable magpie's provider entries take their
	// key from: qwen-specific so a shell or ~/.qwen/.env value of the
	// name is unlikely to shadow the settings' (their priority over it is
	// why "MAGPIE_API_KEY" is not used), and set in the settings' env
	// object while magpie is wired in, which names one of magpie's
	// entries wherever it appears.
	qwenEnvKey = "MAGPIE_QWEN_API_KEY"
)

// qwenCLIVersion is what this machine's qwen CLI says its version is, ""
// unknown: the one on PATH (npm's, or the native installer's link), else
// where 1.x's native installer puts it (qwen install: ~/.local/bin/qwen,
// on Windows ~/.qwen/bin/qwen/qwen.exe), which a GUI started without the
// shell's PATH may not see. A var so tests can set it.
var qwenCLIVersion = qwenInstalled

// qwenInstalled is qwenCLIVersion's lookup for a home.
func qwenInstalled(home string) string {
	native := filepath.Join(home, ".local", "bin", "qwen")
	if runtime.GOOS == "windows" {
		native = filepath.Join(home, ".qwen", "bin", "qwen", "qwen.exe")
	}
	for _, bin := range []string{binAt("qwen"), native} {
		if bin == "" || !isFile(bin) {
			continue
		}
		if v := installedVersion(bin); v != "" {
			return v
		}
	}
	return ""
}

// qwenOneX says whether the qwen whose settings are at path reads 1.x's
// settings (top-level providers, a model keyed provider/model): the CLI's
// version says so. A version magpie cannot learn is taken for 1.x when
// the file has a providers object, else for an older one; a distro's
// version is what its probe found (wslKinds asks qwen's).
func qwenOneX(at place, path string) bool {
	v := at.version
	if at.spell == nil {
		v = qwenCLIVersion(at.home)
	}
	if v != "" {
		// its first number says the line: 1.x's schema is the
		// prerelease's too (v1.0.0-preview), which Newer would take for
		// older than the release
		maj, _, _ := strings.Cut(v, ".")
		return maj == "1" || Newer(v, "1.0.0")
	}
	if p, ok := edit.GetJSON(path, qwenProviders); ok {
		return strings.HasPrefix(strings.TrimSpace(p), "{")
	}
	return false
}

// qwenEntry is one modelProviders.openai member magpie writes, fields
// ordered as Qwen Code orders its own (alphabetically).
type qwenEntry struct {
	BaseURL    string   `json:"baseUrl"`
	EnvKey     string   `json:"envKey"`
	Generation *qwenGen `json:"generationConfig,omitempty"`
	ID         string   `json:"id"`
	Name       string   `json:"name"`
}

// qwenGen is the generationConfig a model's entry may carry.
type qwenGen struct {
	ContextWindowSize int `json:"contextWindowSize,omitempty"`
}

// qwenEntriesAt are magpie's entries for a qwen reaching the gateway at
// v1.
func qwenEntriesAt(v1 string) []qwenEntry {
	var out []qwenEntry
	for _, m := range sharedModels("qwen") {
		// name is what /model shows, the id beside it when they differ:
		// the model's name as every agent's list calls it, by the Provider
		// in model names setting (magpie/<id> before, which none of the
		// setting's ways changed)
		e := qwenEntry{ID: m.ID, Name: m.Name, BaseURL: v1, EnvKey: qwenEnvKey}
		if m.Context > 0 {
			e.Generation = &qwenGen{ContextWindowSize: m.Context}
		}
		out = append(out, e)
	}
	return out
}

// qwen1xModel is one providers.magpie.models member magpie writes, fields
// as Qwen Code 1.x orders its own.
type qwen1xModel struct {
	Model         string `json:"model"`
	DisplayName   string `json:"displayName,omitempty"`
	ContextWindow int    `json:"contextWindow,omitempty"`
}

// qwen1xProvider is the providers.magpie member magpie writes: baseUrl
// the gateway, apiKey the key naming qwen (agentKeyAt) written straight —
// 1.x's parser takes a ${VAR} for an unresolved reference and refuses the
// whole provider over it, and its requests carry Bun's User-Agent and
// nothing of Qwen Code's, so the key is what tells the gateway whose they
// are — model the provider's default, the pick's bare wire id (1.x keys
// it under the provider itself; one of the catalog's, or it adds a model
// of its own beside them), and models the catalog.
type qwen1xProvider struct {
	BaseURL string        `json:"baseUrl"`
	APIKey  string        `json:"apiKey"`
	Model   string        `json:"model,omitempty"`
	Models  []qwen1xModel `json:"models"`
}

// qwen1xEntriesAt is magpie's providers.magpie for a qwen reaching the
// gateway at v1 with the key at key, 1.x's shape of qwenEntriesAt; pick
// is the wired model's wire id, "" for none: the catalog's first. Only
// model.name is keyed magpie/<wire id>; the member's model is the bare
// id, which 1.0.0-preview.2 looks up in models[] (a keyed one there is a
// model it doesn't have, listed as magpie/magpie/<wire id>). A model id
// twice makes 1.x refuse the whole provider, so each is written once.
func qwen1xEntriesAt(v1, key, pick string) qwen1xProvider {
	var ms []qwen1xModel
	seen := map[string]bool{}
	for _, m := range sharedModels("qwen") {
		if m.ID == "" || seen[m.ID] {
			continue
		}
		seen[m.ID] = true
		// displayName is what /model shows, as 0.x's name was
		e := qwen1xModel{Model: m.ID, DisplayName: m.Name}
		if m.Context > 0 {
			e.ContextWindow = m.Context
		}
		ms = append(ms, e)
	}
	model := pick
	if model == "" && len(ms) > 0 {
		model = ms[0].Model
	}
	return qwen1xProvider{BaseURL: v1, APIKey: key, Model: model, Models: ms}
}

// qwenCustom is one modelProviders.openai member as it is in the file:
// its raw JSON, and what of it the picker needs.
type qwenCustom struct {
	raw          json.RawMessage
	id, name     string
	base, envKey string
	ours         bool
}

// qwenCustoms reads modelProviders.openai of a settings.json.
func qwenCustoms(path string) []qwenCustom {
	raw, err := edit.Read(path)
	if err != nil || len(raw) == 0 {
		return nil
	}
	var out []qwenCustom
	all := gjson.GetBytes(jsonc.ToJSONInPlace(raw), qwenModels)
	if !all.IsArray() {
		// no modelProviders (or none of openai): none of magpie's and
		// none of the user's, rather than an error ForEach gives for null
		return nil
	}
	all.ForEach(func(_, v gjson.Result) bool {
		c := qwenCustom{
			raw:    json.RawMessage(v.Raw),
			id:     v.Get("id").String(),
			name:   v.Get("name").String(),
			base:   v.Get("baseUrl").String(),
			envKey: v.Get("envKey").String(),
		}
		c.ours = c.envKey == qwenEnvKey
		out = append(out, c)
		return true
	})
	return out
}

// qwen1xCustom is one top-level providers member as it is in the file:
// its raw JSON, and what of it the picker needs.
type qwen1xCustom struct {
	raw      json.RawMessage
	id, base string
	apiKey   string
	ours     bool
}

// qwen1xCustoms reads providers of a settings.json; key is the key magpie
// writes into its own member, base the gateway's address there.
func qwen1xCustoms(path, key, base string) []qwen1xCustom {
	raw, err := edit.Read(path)
	if err != nil || len(raw) == 0 {
		return nil
	}
	var out []qwen1xCustom
	all := gjson.GetBytes(jsonc.ToJSONInPlace(raw), qwenProviders)
	if !all.IsObject() {
		// no providers (or an array): none of magpie's and none of the
		// user's
		return nil
	}
	all.ForEach(func(id, v gjson.Result) bool {
		c := qwen1xCustom{
			raw:    json.RawMessage(v.Raw),
			id:     id.String(),
			base:   v.Get("baseUrl").String(),
			apiKey: v.Get("apiKey").String(),
		}
		// ours: the member named magpie that carries a key of the
		// gateway's or names its address, so one whose key has since
		// changed is still magpie's to rewrite (and Check's to report)
		c.ours = c.id == magpieID && (key != "" && keyHolds(c.apiKey, key) || base != "" && c.base == base)
		out = append(out, c)
		return true
	})
	return out
}

// qwen1xOurs is magpie's providers.magpie when the file has it, nil when
// it hasn't or it isn't magpie's.
func qwen1xOurs(path, key, base string) *qwen1xCustom {
	cs := qwen1xCustoms(path, key, base)
	for i := range cs {
		if cs[i].ours {
			return &cs[i]
		}
	}
	return nil
}

// qwenModelOf reads settings.model: the model's id, and the baseUrl
// telling one of its two entries apart ("" when unset).
func qwenModelOf(path string) (name, base string) {
	name, _ = edit.GetJSON(path, qwenModel)
	base, _ = edit.GetJSON(path, qwenModelAt)
	return name, base
}

// qwenPrune takes a parent key out once the last thing in it is gone: the
// "env": {} or "modelProviders": {} that emptying magpie's writes would
// leave was never the user's.
func qwenPrune(path, parent string) error {
	if v, ok := edit.GetJSON(path, parent); ok && strings.TrimSpace(v) == "{}" {
		return edit.DelJSON(path, parent)
	}
	return nil
}

// qwenFind finds the entry settings.model points at: by id and baseUrl,
// or the first of the id when no baseUrl is set.
func qwenFind(cs []qwenCustom, name, base string) *qwenCustom {
	for i := range cs {
		if cs[i].id == name && (base == "" || cs[i].base == base) {
			return &cs[i]
		}
	}
	return nil
}

func qwen(home string) *Agent { return qwenIn(here(home)) }

// qwenIn is Qwen Code at a place: this machine's home, or a WSL distro's
// (see wsl.go), whose entries name the gateway as the distro reaches it,
// with the key it takes from there.
func qwenIn(at place) *Agent {
	dir := at.join(".qwen")
	if d := at.getenv("QWEN_HOME"); d != "" {
		dir = d
	}
	path := filepath.Join(dir, "settings.json")
	entries := func() []qwenEntry { return qwenEntriesAt(at.v1()) }
	key1x := func() string { return agentKeyAt("qwen", at.gw()) }
	entries1x := func(pick string) qwen1xProvider { return qwen1xEntriesAt(at.v1(), key1x(), pick) }
	ours1x := func() *qwen1xCustom { return qwen1xOurs(path, key1x(), at.v1()) }
	keyName := "qwen:" + path + ":" + qwenModel
	keyBase := "qwen:" + path + ":" + qwenModelAt
	keyAuth := "qwen:" + path + ":" + qwenAuth
	// keyAuthSeen marks the user's own auth type already stashed (or
	// known absent), so a later wire doesn't take magpie's own "openai"
	// for it
	keyAuthSeen := keyAuth + ".seen"
	keyEnv := "qwen:" + path + ":" + qwenEnv

	// get spells an entry of magpie's as the catalog does
	get := func() string {
		name, base := qwenModelOf(path)
		if name == "" {
			return ""
		}
		if c := qwenFind(qwenCustoms(path), name, base); c != nil && c.ours {
			return magpieID + "/" + c.id
		}
		return name
	}

	// setEnvKey writes env.MAGPIE_API_KEY as the gateway's key; with=false
	// puts back what was stashed, or takes the key out where it still is
	// magpie's. A value of the user's own under that name is stashed before
	// it is replaced and never removed: magpie only removes what it wrote.
	setEnvKey := func(with bool) error {
		if with {
			if v, ok := edit.GetJSON(path, qwenEnv); ok && v != at.gwKey() {
				stash(map[string]string{keyEnv: v})
			}
			return edit.SetJSON(path, edit.KV{Path: qwenEnv, Value: at.gwKey()})
		}
		if was := unstash(keyEnv); was != "" {
			return edit.SetJSON(path, edit.KV{Path: qwenEnv, Value: was})
		}
		if v, ok := edit.GetJSON(path, qwenEnv); ok && v == at.gwKey() {
			if err := edit.DelJSON(path, qwenEnv); err != nil {
				return err
			}
			return qwenPrune(path, "env")
		}
		return nil
	}

	// setAuth sets security.auth.selectedType to openai while magpie's
	// models are the pick (skipping the /auth prompt), stashing the user's
	// own; with=false puts it back, or takes the key out where it never
	// was, pruning the empty security.auth and security it would leave.
	setAuth := func(with bool) error {
		if with {
			// the user's own value is stashed once, whatever it is —
			// "openai" of their own too, or it can't be told from
			// magpie's on a later wire or Sync and comes off with it
			if _, seen := stashShared()[keyAuthSeen]; !seen {
				kv := map[string]string{keyAuthSeen: "1"}
				if v, ok := edit.GetJSON(path, qwenAuth); ok {
					kv[keyAuth] = v
				}
				stash(kv)
			}
			return edit.SetJSON(path, edit.KV{Path: qwenAuth, Value: "openai"})
		}
		forget(keyAuthSeen)
		if was := unstash(keyAuth); was != "" {
			return edit.SetJSON(path, edit.KV{Path: qwenAuth, Value: was})
		}
		if err := edit.DelJSON(path, qwenAuth); err != nil {
			return err
		}
		if err := qwenPrune(path, "security.auth"); err != nil {
			return err
		}
		return qwenPrune(path, "security")
	}

	// setPct writes the share of the window Qwen Code compacts at, the
	// percent the user picked for it (settings.AgentCompactPcts), while
	// magpie's models are in it (with); without them, or with none
	// picked, magpie's comes out. One the user set is theirs, left as it
	// is: a value is magpie's only while it is what magpie last wrote.
	keyPct := "qwen:" + path + ":" + qwenCompactPct
	setPct := func(with bool) error {
		cur, has := edit.GetJSON(path, qwenCompactPct)
		if has && (cur == "" || cur != stashShared()[keyPct]) {
			forget(keyPct)
			return nil
		}
		p := settings.Load().CompactPercent("qwen")
		if !with || p == 0 || p == 100 {
			forget(keyPct)
			if !has {
				return nil
			}
			if err := edit.DelJSON(path, qwenCompactPct); err != nil {
				return err
			}
			return qwenPrune(path, "context")
		}
		v := strconv.FormatFloat(float64(p)/100, 'f', -1, 64)
		stash(map[string]string{keyPct: v})
		if cur == v {
			return nil
		}
		return edit.SetJSON(path, edit.KV{Path: qwenCompactPct, Value: json.RawMessage(v)})
	}

	// setProviders writes modelProviders.openai with the user's own and,
	// when with, magpie's after them; none left takes the array out. A
	// with=false when none were magpie's changes nothing.
	setProviders := func(with bool) error {
		if err := setPct(with); err != nil {
			return err
		}
		var ms []any
		var had bool
		for _, c := range qwenCustoms(path) {
			if c.ours {
				had = true
				continue
			}
			ms = append(ms, c.raw)
		}
		if with {
			if err := setEnvKey(true); err != nil {
				return err
			}
			if err := setAuth(true); err != nil {
				return err
			}
			for _, e := range entries() {
				ms = append(ms, e)
			}
		} else if !had {
			// nothing of magpie's left: a key it left behind, and the
			// auth type it set, still go
			if err := setEnvKey(false); err != nil {
				return err
			}
			return setAuth(false)
		}
		if len(ms) > 0 {
			if err := edit.SetJSON(path, edit.KV{Path: qwenModels, Value: ms}); err != nil {
				return err
			}
		} else if err := edit.DelJSON(path, qwenModels); err != nil {
			return err
		}
		if !with {
			if err := setEnvKey(false); err != nil {
				return err
			}
			if err := setAuth(false); err != nil {
				return err
			}
			return qwenPrune(path, "modelProviders")
		}
		return nil
	}

	// setProviders1x writes providers with the user's own and, when with,
	// magpie's member among them — the member carrying the key naming qwen
	// and the pick as its model; none left takes the object out. A
	// with=false when none were magpie's changes nothing.
	setProviders1x := func(with bool, pick string) error {
		keep := map[string]json.RawMessage{}
		var had bool
		for _, c := range qwen1xCustoms(path, key1x(), at.v1()) {
			if c.ours {
				had = true
				continue
			}
			keep[c.id] = c.raw
		}
		if with {
			if err := setAuth(true); err != nil {
				return err
			}
			e, err := json.Marshal(entries1x(pick))
			if err != nil {
				return err
			}
			keep[magpieID] = e
		} else if !had {
			// nothing of magpie's left: the auth type it set still goes
			return setAuth(false)
		}
		if len(keep) > 0 {
			if err := edit.SetJSON(path, edit.KV{Path: qwenProviders, Value: keep}); err != nil {
				return err
			}
		} else if err := edit.DelJSON(path, qwenProviders); err != nil {
			return err
		}
		if !with {
			if err := setAuth(false); err != nil {
				return err
			}
			return qwenPrune(path, qwenProviders)
		}
		return nil
	}

	// dropLegacy takes magpie's 0.x wiring out of a file a 1.x qwen now
	// reads: the entries it wrote in modelProviders.openai (the user's
	// own stay), the key it left in the env object, and the baseUrl
	// beside model.name — 1.x's schema refuses all three, and the key's
	// value of the user's own is put back from where an older magpie
	// stashed it. The compact share magpie wrote goes too: 1.x has no such
	// setting (a user's own stays). It runs on both ways, in and out, so
	// such a wiring goes whenever magpie next touches the file.
	dropLegacy := func() error {
		if err := setPct(false); err != nil {
			return err
		}
		var ms []any
		var had bool
		for _, c := range qwenCustoms(path) {
			if c.ours {
				had = true
				continue
			}
			ms = append(ms, c.raw)
		}
		if had {
			if len(ms) > 0 {
				if err := edit.SetJSON(path, edit.KV{Path: qwenModels, Value: ms}); err != nil {
					return err
				}
			} else if err := edit.DelJSON(path, qwenModels); err != nil {
				return err
			} else if err := qwenPrune(path, "modelProviders"); err != nil {
				return err
			}
		}
		if v, ok := edit.GetJSON(path, qwenEnv); ok && v == at.gwKey() {
			if was := unstash(keyEnv); was != "" {
				if err := edit.SetJSON(path, edit.KV{Path: qwenEnv, Value: was}); err != nil {
					return err
				}
			} else {
				if err := edit.DelJSON(path, qwenEnv); err != nil {
					return err
				}
				if err := qwenPrune(path, "env"); err != nil {
					return err
				}
			}
		}
		if _, ok := edit.GetJSON(path, qwenModelAt); ok {
			if err := edit.DelJSON(path, qwenModelAt); err != nil {
				return err
			}
			if v, ok := edit.GetJSON(path, "model"); ok && strings.TrimSpace(v) == "{}" {
				if err := edit.DelJSON(path, "model"); err != nil {
					return err
				}
			}
		}
		return nil
	}

	// put sets settings.model to (name, base), or takes it out for "":
	// the "model": {} that Qwen Code never wrote is removed with its last
	// member.
	put := func(name, base string) error {
		if name != "" {
			if base != "" {
				if err := edit.SetJSON(path, edit.KV{Path: qwenModelAt, Value: base}); err != nil {
					return err
				}
			} else if err := edit.DelJSON(path, qwenModelAt); err != nil {
				// baseUrl unset stays unset: qwen treats "" as a real
				// endpoint of its own in the composite match
				return err
			}
			return edit.SetJSON(path, edit.KV{Path: qwenModel, Value: name})
		}
		if err := edit.DelJSON(path, qwenModelAt); err != nil {
			return err
		}
		if err := edit.DelJSON(path, qwenModel); err != nil {
			return err
		}
		if v, ok := edit.GetJSON(path, "model"); ok && strings.TrimSpace(v) == "{}" {
			return edit.DelJSON(path, "model")
		}
		return nil
	}

	// put1x sets model.name — a 1.x qwen keys a model provider/model, and
	// its schema takes nothing beside it in model — or takes it out for
	// "", the "model": {} it would leave going with its last member.
	put1x := func(name string) error {
		if name != "" {
			return edit.SetJSON(path, edit.KV{Path: qwenModel, Value: name})
		}
		if err := edit.DelJSON(path, qwenModel); err != nil {
			return err
		}
		if v, ok := edit.GetJSON(path, "model"); ok && strings.TrimSpace(v) == "{}" {
			return edit.DelJSON(path, "model")
		}
		return nil
	}

	// set1x is a 1.x qwen's wiring: magpie's member among the top-level
	// providers, carrying the key naming qwen and the pick's wire id as
	// its model, the auth type openai, and
	// model.name "magpie/<wire id>"; anything else of magpie's — the 0.x
	// wiring its older self left — goes either way. A pick of the user's
	// own, or a reset, takes magpie's wiring out and puts what they had
	// back.
	// onMagpie1x says model.name is magpie's, the user's own model stashed
	// from it already: keyed magpie/<wire id>, or the bare id of one of
	// magpie's 0.x entries (no model of 1.x's)
	onMagpie1x := func() bool {
		name, base := qwenModelOf(path)
		if strings.HasPrefix(name, magpieID+"/") {
			return true
		}
		c := qwenFind(qwenCustoms(path), name, base)
		return c != nil && c.ours
	}
	set1x := func(v string) error {
		if ref, ok := strings.CutPrefix(v, magpieID+"/"); ok && isMagpie(ref) {
			// what the user had goes to the stash unless it was magpie's
			// already
			name, _ := qwenModelOf(path)
			if !onMagpie1x() {
				kv := map[string]string{}
				if name != "" {
					kv[keyName] = name
				} else {
					forget(keyName)
				}
				stash(kv)
			}
			if err := setProviders1x(true, ref); err != nil {
				return err
			}
			if err := dropLegacy(); err != nil {
				return err
			}
			return put1x(magpieID + "/" + ref)
		}
		if onMagpie1x() {
			// back to what the user had, or nothing (a baseUrl stashed
			// beside it by a 0.x wire means nothing to 1.x)
			if v == "" {
				v = unstash(keyName)
				forget(keyBase)
			} else {
				forget(keyName, keyBase)
			}
		}
		if err := put1x(v); err != nil {
			return err
		}
		if err := dropLegacy(); err != nil {
			return err
		}
		return setProviders1x(false, "")
	}

	return atomic(&Agent{
		ID: "qwen", Name: "Qwen Code", Icon: "qwen-color", Aliases: []string{"qwen-code", "qwen-cli"}, Spelled: prefixed,
		// qwen's requests carry QwenCode/<version> (packages/core/src/core/
		// openaiContentGenerator/provider/default.ts buildHeaders)
		UA:  []string{"qwencode"},
		Bin: "qwen", Dir: dir, Path: path,
		ListOnly:  true,
		Telemetry: usageStatsTelemetry(at, path, "qwen"),
		Sync: func() error {
			if ours1x() == nil && qwenOneX(at, path) {
				// magpie's 0.x wiring under a qwen now 1.x, which lists
				// none of it: rewired in 1.x's shape, the pick kept
				name, base := qwenModelOf(path)
				// (what the user had before magpie stays in the stash,
				// where the 0.x wire put it; its baseUrl means nothing to
				// 1.x)
				pick := ""
				if c := qwenFind(qwenCustoms(path), name, base); c != nil && c.ours {
					pick = c.id
				} else if !slices.ContainsFunc(qwenCustoms(path), func(c qwenCustom) bool { return c.ours }) {
					return nil
				}
				if err := setProviders1x(true, pick); err != nil {
					return err
				}
				if err := dropLegacy(); err != nil {
					return err
				}
				if pick == "" {
					// magpie's entries were there, its model not the pick
					return nil
				}
				forget(keyBase)
				return put1x(magpieID + "/" + pick)
			}
			if ours1x() != nil {
				// the pick (model.name magpie/<wire id>) stays the
				// member's model through the refresh; none, the
				// catalog's first
				pick := ""
				if name, _ := qwenModelOf(path); name != "" {
					if ref, ok := strings.CutPrefix(name, magpieID+"/"); ok && isMagpie(ref) {
						pick = ref
					}
				}
				if err := setProviders1x(true, pick); err != nil {
					return err
				}
				return dropLegacy()
			}
			for _, c := range qwenCustoms(path) {
				if c.ours {
					return setProviders(true)
				}
			}
			return nil
		},
		Notice: func() string {
			if Running(`(^|/)qwen( |$)`) {
				return noticeQwen.String()
			}
			return ""
		},
		Check: func() string {
			// settings.model is magpie's by the entry it names, wherever
			// that entry points: another address is drift to report, not
			// a model of the user's
			name, _ := qwenModelOf(path)
			if name == "" {
				return ""
			}
			// a 1.x wiring: model.name keyed provider/model, magpie's
			// member among providers, carrying the key naming qwen
			if _, onMagpie := strings.CutPrefix(name, magpieID+"/"); onMagpie {
				if mp := ours1x(); mp != nil {
					if d := wiringOff("Qwen Code", path, func(k string) (string, bool) {
						if k == "apiKey" {
							return mp.apiKey, true
						}
						return mp.base, true
					}, "baseUrl", at.v1(), "apiKey", key1x()); d != "" {
						return d
					}
					if v, ok := edit.GetJSON(path, qwenAuth); !ok || v != "openai" {
						return "Qwen Code's security.auth.selectedType (settings.json) no longer is openai, so it asks /auth instead of using magpie"
					}
					return ""
				}
			}
			var c *qwenCustom
			cs := qwenCustoms(path)
			for i := range cs {
				if cs[i].ours && cs[i].id == name {
					c = &cs[i]
					break
				}
			}
			if c == nil {
				return ""
			}
			if v, _ := edit.GetJSON(path, qwenEnv); !keyHolds(v, at.gwKey()) {
				return "Qwen Code's " + qwenEnv + " (settings.json) no longer is magpie's key, so magpie's models have none"
			}
			if v, ok := edit.GetJSON(path, qwenAuth); !ok || v != "openai" {
				return "Qwen Code's security.auth.selectedType (settings.json) no longer is openai, so it asks /auth instead of using magpie"
			}
			return wiringOff("Qwen Code", path, func(k string) (string, bool) {
				g := gjson.GetBytes(c.raw, k)
				return g.String(), g.Exists()
			}, "baseUrl", at.v1())
		},
		Fields: []Field{{
			Key: "model", Label: "model",
			Get: get,
			Set: func(v string) error {
				if qwenOneX(at, path) {
					return set1x(v)
				}
				curName, curBase := qwenModelOf(path)
				ours := qwenFind(qwenCustoms(path), curName, curBase)
				onOurs := ours != nil && ours.ours
				if ref, ok := strings.CutPrefix(v, magpieID+"/"); ok && isMagpie(ref) {
					if !onOurs {
						kv := map[string]string{keyBase: curBase}
						if curName != "" {
							kv[keyName] = curName
						} else {
							forget(keyName)
						}
						stash(kv)
					}
					if err := setProviders(true); err != nil {
						return err
					}
					return put(ref, at.v1())
				}
				base := ""
				fromStash := false
				if onOurs {
					// back to what the user had, name and its baseUrl
					if v == "" {
						v, base, fromStash = unstash(keyName), unstash(keyBase), true
					} else {
						forget(keyName, keyBase)
					}
				}
				if v != "" && !fromStash {
					if c := qwenFind(qwenCustoms(path), v, ""); c != nil {
						base = c.base
					}
				}
				if err := put(v, base); err != nil {
					return err
				}
				return setProviders(false)
			},
			Options: func(cur map[string]string) []Option {
				return withVia(qwenOwnOptions(path, key1x(), at.v1(), cur["model"]), "qwen", magpieID+"/")
			},
		}},
	}, path)
}

// qwenOwnOptions are the models of the user's own the settings file has:
// 1.x's providers (each member's models[].model, keyed provider/model as
// 1.x keys a model of its own) and 0.x's modelProviders.openai entries
// that aren't magpie's, and the current pick; key and base are what
// magpie writes into its own member, by which it is told from theirs.
func qwenOwnOptions(path, key, base, cur string) []Option {
	seen := map[string]bool{}
	var out []Option
	for _, c := range qwen1xCustoms(path, key, base) {
		if c.ours {
			continue
		}
		ms := gjson.GetBytes(c.raw, "models")
		if !ms.IsArray() {
			continue
		}
		ms.ForEach(func(_, m gjson.Result) bool {
			id := m.Get("model").String()
			if id == "" || seen[c.id+"/"+id] {
				return true
			}
			seen[c.id+"/"+id] = true
			label := m.Get("displayName").String()
			if label == "" || label == id {
				label = ""
			}
			out = append(out, Option{Value: c.id + "/" + id, Label: label, Icon: modelIcon("", id)})
			return true
		})
	}
	for _, c := range qwenCustoms(path) {
		if c.ours || seen[c.id] {
			continue
		}
		seen[c.id] = true
		label := c.name
		if label == "" || label == c.id {
			label = ""
		}
		out = append(out, Option{Value: c.id, Label: label, Icon: modelIcon("", c.id)})
	}
	if cur != "" && !seen[cur] && !strings.HasPrefix(cur, magpieID+"/") {
		out = append([]Option{{Value: cur, Icon: modelIcon("", cur)}}, out...)
	}
	return group("Qwen Code", out)
}

// what qwen says after a change (notice.go)
var (
	noticeQwen = newNotice("Qwen Code reads a session's model at start-up — start a new session, or /model anew, to use this.")
)
