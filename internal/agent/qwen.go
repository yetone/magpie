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
//
// Each model also says what it takes (#8363), or Qwen Code takes one of
// magpie's for a model that sees no image and doesn't think. 1.x reads
// models[].capabilities (parseCapabilities in parser.ts; its built-in
// answers are for Alibaba's models alone): vision, and thinking {modes,
// supportsEffort, supportedEffortLevels}, written as Qwen Code's own
// preset installer writes them (qwen1xCapsOf). 0.x reads
// generationConfig.modalities {image, pdf, audio, video} and with none
// guesses from the model's name, text alone for a name it doesn't know
// (defaultModalities; qwenModalities). 0.x's generationConfig.reasoning is
// the effort the user chose (false, or {effort, budget_tokens}), not what
// the model can do, so magpie writes none. A value the user wrote by hand
// in one of these on a model of magpie's stays (qwenKept).

import (
	"encoding/json"
	"maps"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/tidwall/gjson"
	"github.com/tidwall/jsonc"

	"github.com/yetone/magpie/internal/catalog"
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
	// a qwen first on PATH that has no version is not the CLI; the next
	// one may be
	bins := append(slices.Collect(binsFrom(binAt("qwen"), "qwen")), native)
	for _, bin := range bins {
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

// qwenGen is the generationConfig a model's entry may carry: its window,
// and the kinds of input it takes, magpie's (qwenModalities) or the
// user's own as they wrote it (qwenEntriesKept).
type qwenGen struct {
	ContextWindowSize int             `json:"contextWindowSize,omitempty"`
	Modalities        json.RawMessage `json:"modalities,omitempty"`
}

// qwenKinds are the input kinds 0.x's generationConfig.modalities names
// (InputModalities in core/contentGenerator.ts), in its order.
var qwenKinds = []string{"image", "pdf", "audio", "video"}

// qwenModalities is generationConfig.modalities for m, each kind it takes
// as true: image when it sees (Images, Vision's stand-in included), and
// the pdf, audio and video its source listed, as openCodeInputs decides
// them. None is {} when its input is known, which 0.x reads as text
// alone, and nil, left out, when it isn't, so 0.x keeps its guess from
// the model's name.
func qwenModalities(m catalog.Model) json.RawMessage {
	in := orderedJSON{}
	for _, k := range qwenKinds {
		if k == "image" && m.Images || k != "image" && slices.Contains(m.InputModalities, k) {
			in = append(in, jsonPair{k, true})
		}
	}
	if len(in) == 0 && m.InputModalities == nil && m.ImageInput == nil {
		return nil
	}
	b, _ := json.Marshal(in)
	return b
}

// qwenEntriesAt are magpie's entries for a qwen reaching the gateway at
// v1; pick is the wired model's wire id, "" for none. It has an entry while
// the gateway answers for it, or magpie can't tell (sharedModelsWith):
// Qwen Code finds its model by its entry.
func qwenEntriesAt(v1, pick string) []qwenEntry {
	var out []qwenEntry
	for _, m := range sharedModelsWith("qwen", pick) {
		// name is what /model shows, the id beside it when they differ:
		// the model's name as every agent's list calls it, by the Provider
		// in model names setting (magpie/<id> before, which none of the
		// setting's ways changed)
		e := qwenEntry{ID: m.ID, Name: m.Name, BaseURL: v1, EnvKey: qwenEnvKey}
		if in := qwenModalities(m); m.Context > 0 || in != nil {
			e.Generation = &qwenGen{ContextWindowSize: max(m.Context, 0), Modalities: in}
		}
		out = append(out, e)
	}
	return out
}

// qwen1xModel is one providers.magpie.models member magpie writes, fields
// as Qwen Code 1.x orders its own.
type qwen1xModel struct {
	Model         string      `json:"model"`
	DisplayName   string      `json:"displayName,omitempty"`
	ContextWindow int         `json:"contextWindow,omitempty"`
	Capabilities  *qwen1xCaps `json:"capabilities,omitempty"`
	// raw is the member as the file has it, written in place of the rest
	// (qwenStays)
	raw json.RawMessage
}

func (m qwen1xModel) MarshalJSON() ([]byte, error) {
	if m.raw != nil {
		return m.raw, nil
	}
	type plain qwen1xModel
	return json.Marshal(plain(m))
}

// qwenStays is the entry of the model a qwen is on among have, magpie's in
// its file now, each naming its model at id: nil where it has none, or
// magpie knows the model and writes the entry itself. While the model's
// provider is off for a while, or its plugin hasn't answered, magpie has
// nothing of it but its name (unsure), so the entry stays as it is. Written
// without one, Qwen Code was on a model it had no entry of, and read as
// taken off magpie in its own files.
func qwenStays(pick, id string, have []json.RawMessage) json.RawMessage {
	i := slices.IndexFunc(have, func(e json.RawMessage) bool { return pick != "" && gjson.GetBytes(e, id).String() == pick })
	if i < 0 || !unsure("qwen", pick) {
		return nil
	}
	return have[i]
}

// qwen1xCaps is a model's capabilities as 1.x reads them
// (parseCapabilities in parser.ts): vision, false when left out, and
// thinking, off when left out. Each is magpie's (qwen1xCapsOf) or the
// user's own as they wrote it (qwen1xKept).
type qwen1xCaps struct {
	Vision   json.RawMessage `json:"vision,omitempty"`
	Thinking json.RawMessage `json:"thinking,omitempty"`
}

// qwen1xThinking is capabilities.thinking as magpie writes it, the
// members Qwen Code's own preset installer writes for a model
// (buildModelEntry in presets/install.ts). 1.x takes a model for one that
// thinks when modes has a member (enabled or adaptive; an object without
// modes is refused), and offers the levels of supportedEffortLevels,
// which it takes only beside supportsEffort true; supportsEffort true
// with no list is every level, so the two are written together or not at
// all.
type qwen1xThinking struct {
	Modes                 []string `json:"modes"`
	SupportsEffort        bool     `json:"supportsEffort,omitempty"`
	SupportedEffortLevels []string `json:"supportedEffortLevels,omitempty"`
}

// qwen1xEffortOrder is the reasoning levels 1.x takes in
// supportedEffortLevels, weakest first
// (CUSTOM_PROVIDER_REASONING_EFFORT_LEVELS). Any other word there is an
// issue, and one issue makes 1.x leave the whole provider out.
var qwen1xEffortOrder = []string{"low", "medium", "high", "xhigh", "max"}

// qwen1xEfforts are the levels of in that 1.x names, in its order, read
// lower case: a vendor's light is low and extra_high is xhigh
// (catalog.EffortLevel), which the gateway fits back; none, minimal,
// ultra and words it doesn't name are left out.
func qwen1xEfforts(in []string) []string {
	var out []string
	for _, l := range qwen1xEffortOrder {
		if slices.ContainsFunc(in, func(e string) bool { return catalog.EffortLevel(strings.ToLower(strings.TrimSpace(e))) == l }) {
			out = append(out, l)
		}
	}
	return out
}

// qwen1xCapsOf is the capabilities to write for m, nil for none: vision
// when it takes images (Images, Vision's stand-in included), and thinking
// when it thinks, with the levels 1.x names. A model that thinks with a
// switch alone, or at levels 1.x has no name for, is one that thinks with
// no levels to offer.
func qwen1xCapsOf(m catalog.Model) *qwen1xCaps {
	var c qwen1xCaps
	if m.Images {
		c.Vision = json.RawMessage("true")
	}
	if levels := qwen1xEfforts(m.Efforts); m.Reasoning || len(levels) > 0 {
		c.Thinking, _ = json.Marshal(qwen1xThinking{Modes: []string{"enabled"}, SupportsEffort: len(levels) > 0, SupportedEffortLevels: levels})
	}
	if c.Vision == nil && c.Thinking == nil {
		return nil
	}
	return &c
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
	for _, m := range sharedModelsWith("qwen", pick) {
		if m.ID == "" || seen[m.ID] {
			continue
		}
		seen[m.ID] = true
		// displayName is what /model shows, as 0.x's name was
		e := qwen1xModel{Model: m.ID, DisplayName: m.Name, Capabilities: qwen1xCapsOf(m)}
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

// qwenWantedKey is where the stash keeps what magpie has written into
// each model's capability fields in the settings.json at path, as JSON:
// {model: {field: [value, …]}}, each value as qwenSame spells it, newest
// last.
func qwenWantedKey(path string) string { return "qwen:" + path + ":wanted" }

// qwenKept tells the user's own capability values from magpie's in the
// settings.json at path (#8363), as openBotKept does for OpenBot's file.
// want is what magpie writes now and have what the file holds, each by
// model and by field of fields, as qwenSame spells a value ("" or no
// member: left out). A value in the file is the user's when it is none
// magpie has written there: magpie wrote none of these fields before, so
// with no record a value in the file is the user's too. Those are named
// in what it returns, for the caller to write in place of magpie's. The
// user's word in magpie on the same thing (the model's Images or
// reasoning levels in the editor) is written over theirs, as outputsKept
// does. It records what magpie wrote.
func qwenKept(at place, path string, fields []string, want, have map[string]map[string]string) map[string]map[string]bool {
	key := qwenWantedKey(at.real(path))
	rec := map[string]map[string][]string{}
	if v := at.stashShared()[key]; v != "" && json.Unmarshal([]byte(v), &rec) != nil {
		rec = map[string]map[string][]string{}
	}
	next := map[string]map[string][]string{}
	own := map[string]map[string]bool{}
	var s *settings.Settings
	for id, w := range want {
		for _, f := range fields {
			was := rec[id][f]
			kept := false
			if file, has := have[id][f]; has && file != w[f] && !slices.Contains(was, file) {
				if s == nil {
					l := settings.Load()
					s = &l
				}
				if kept = !qwenSetIn(*s, f, id); kept {
					if own[id] == nil {
						own[id] = map[string]bool{}
					}
					own[id][f] = true
				}
			}
			if !kept && w[f] != "" && !slices.Contains(was, w[f]) {
				was = append(slices.Clone(was), w[f])
				if len(was) > outputsRemembered {
					was = was[len(was)-outputsRemembered:]
				}
			}
			if len(was) > 0 {
				if next[id] == nil {
					next[id] = map[string][]string{}
				}
				next[id][f] = was
			}
		}
	}
	if !maps.EqualFunc(rec, next, func(a, b map[string][]string) bool { return maps.EqualFunc(a, b, slices.Equal) }) {
		b, _ := json.Marshal(next)
		if len(next) == 0 {
			b = nil
		}
		at.stash(map[string]string{key: string(b)})
	}
	return own
}

// qwenSame is raw, a JSON value, spelled one way: no spaces, and every
// object's members in key order, so a value Qwen Code or an editor wrote
// back with its members in another order is still the value magpie
// wrote. "" for none, and raw itself when it isn't JSON.
func qwenSame(raw string) string {
	var v any
	if raw == "" || json.Unmarshal([]byte(raw), &v) != nil {
		return raw
	}
	b, err := json.Marshal(v)
	if err != nil {
		return raw
	}
	return string(b)
}

// qwenSetIn says the user set, in magpie, what field f of the model Qwen
// Code lists as id says: whether it takes images, or its reasoning
// levels.
func qwenSetIn(s settings.Settings, f, id string) bool {
	if f == "thinking" {
		_, ok := s.ModelEfforts[id]
		return ok || s.ModelReasonless[id]
	}
	_, ok := s.ModelImages[id]
	return ok
}

// qwen1xKept keeps, in ms (the models magpie writes into providers.magpie
// of the file at path), a capabilities.vision or capabilities.thinking
// the user wrote by hand on one of them, where have is magpie's models in
// the file now (qwenKept). thinking is kept whole: its members are valid
// together or not at all. A value of a type 1.x refuses (it takes a
// boolean and an object) is not kept.
func qwen1xKept(at place, path string, ms []qwen1xModel, have gjson.Result) {
	want, file, raw := map[string]map[string]string{}, map[string]map[string]string{}, map[string]gjson.Result{}
	for _, m := range ms {
		w := map[string]string{}
		if c := m.Capabilities; c != nil {
			w["vision"], w["thinking"] = qwenSame(string(c.Vision)), qwenSame(string(c.Thinking))
		}
		want[m.Model] = w
	}
	for _, c := range have.Array() {
		id, f := c.Get("model").String(), map[string]string{}
		if v := c.Get("capabilities.vision"); v.IsBool() {
			f["vision"] = qwenSame(v.Raw)
		}
		if v := c.Get("capabilities.thinking"); v.IsObject() {
			f["thinking"] = qwenSame(v.Raw)
		}
		file[id], raw[id] = f, c.Get("capabilities")
	}
	own := qwenKept(at, path, []string{"vision", "thinking"}, want, file)
	for i := range ms {
		o, was := own[ms[i].Model], raw[ms[i].Model]
		if len(o) == 0 {
			continue
		}
		if ms[i].Capabilities == nil {
			ms[i].Capabilities = &qwen1xCaps{}
		}
		if o["vision"] {
			ms[i].Capabilities.Vision = json.RawMessage(was.Get("vision").Raw)
		}
		if o["thinking"] {
			ms[i].Capabilities.Thinking = json.RawMessage(was.Get("thinking").Raw)
		}
	}
}

// qwenEntriesKept keeps, in es (the entries magpie writes into
// modelProviders.openai of the file at path), a generationConfig.modalities
// the user wrote by hand on one of them, where have is magpie's entries
// in the file now (qwenKept). One that is no object, which 0.x takes, is
// not kept.
func qwenEntriesKept(at place, path string, es []qwenEntry, have []json.RawMessage) {
	want, file, raw := map[string]map[string]string{}, map[string]map[string]string{}, map[string]string{}
	for _, e := range es {
		w := map[string]string{}
		if e.Generation != nil {
			w["modalities"] = qwenSame(string(e.Generation.Modalities))
		}
		want[e.ID] = w
	}
	for _, h := range have {
		c := gjson.ParseBytes(h)
		id, f := c.Get("id").String(), map[string]string{}
		if v := c.Get("generationConfig.modalities"); v.IsObject() {
			f["modalities"], raw[id] = qwenSame(v.Raw), v.Raw
		}
		file[id] = f
	}
	own := qwenKept(at, path, []string{"modalities"}, want, file)
	for i := range es {
		if !own[es[i].ID]["modalities"] {
			continue
		}
		if es[i].Generation == nil {
			es[i].Generation = &qwenGen{}
		}
		es[i].Generation.Modalities = json.RawMessage(raw[es[i].ID])
	}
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

// qwenEntryAt is raw, an entry of modelProviders.openai, with its baseUrl
// the gateway at v1: as it is when it already names that.
func qwenEntryAt(raw json.RawMessage, v1 string) (json.RawMessage, error) {
	if gjson.GetBytes(raw, "baseUrl").String() == v1 {
		return raw, nil
	}
	e := map[string]json.RawMessage{}
	if err := json.Unmarshal(raw, &e); err != nil {
		return nil, err
	}
	e["baseUrl"], _ = json.Marshal(v1)
	return json.Marshal(e)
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
// with the key it takes from there. Each change is one write of its
// settings (oneWrite).
func qwenIn(at place) *Agent {
	dir := at.join(".qwen")
	if d := at.getenv("QWEN_HOME"); d != "" {
		dir = d
	}
	return oneWrite(at, func() {}, func(at place, files []string) *Agent {
		return qwenOn(at, dir, files[0])
	}, filepath.Join(dir, "settings.json"))
}

// qwenOn is Qwen Code on its settings.json at path: the file, or its text
// in memory while a change to it is made.
func qwenOn(at place, dir, path string) *Agent {
	stash, unstash, forget, stashShared := at.stash, at.unstash, at.forget, at.stashShared
	file := at.real(path) // what the stash's keys name it by
	entries := func(pick string) []qwenEntry { return qwenEntriesAt(at.v1(), pick) }
	key1x := func() string { return agentKeyAt("qwen", at.gw()) }
	entries1x := func(pick string) qwen1xProvider { return qwen1xEntriesAt(at.v1(), key1x(), pick) }
	ours1x := func() *qwen1xCustom { return qwen1xOurs(path, key1x(), at.v1()) }
	keyName := "qwen:" + file + ":" + qwenModel
	keyBase := "qwen:" + file + ":" + qwenModelAt
	keyAuth := "qwen:" + file + ":" + qwenAuth
	// keyAuthSeen marks the user's own auth type already stashed (or
	// known absent), so a later wire doesn't take magpie's own "openai"
	// for it
	keyAuthSeen := keyAuth + ".seen"
	keyEnv := "qwen:" + file + ":" + qwenEnv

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
	keyPct := "qwen:" + file + ":" + qwenCompactPct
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
	setProviders := func(with bool, pick string) error {
		if err := setPct(with); err != nil {
			return err
		}
		var ms []any
		var had bool
		var ours []json.RawMessage
		for _, c := range qwenCustoms(path) {
			if c.ours {
				had = true
				ours = append(ours, c.raw)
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
			es := entries(pick)
			qwenEntriesKept(at, path, es, ours)
			stays := qwenStays(pick, "id", ours)
			for _, e := range es {
				if e.ID == pick && stays != nil {
					// the gateway's address is as it is now
					raw, err := qwenEntryAt(stays, e.BaseURL)
					if err != nil {
						return err
					}
					ms = append(ms, raw)
					continue
				}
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
		var ours json.RawMessage
		for _, c := range qwen1xCustoms(path, key1x(), at.v1()) {
			if c.ours {
				had = true
				ours = c.raw
				continue
			}
			keep[c.id] = c.raw
		}
		if with {
			if err := setAuth(true); err != nil {
				return err
			}
			mp, have := entries1x(pick), gjson.GetBytes(ours, "models")
			qwen1xKept(at, path, mp.Models, have)
			var was []json.RawMessage
			for _, m := range have.Array() {
				was = append(was, json.RawMessage(m.Raw))
			}
			if stays := qwenStays(pick, "model", was); stays != nil {
				for i := range mp.Models {
					if mp.Models[i].Model == pick {
						mp.Models[i].raw = stays
					}
				}
			}
			e, err := json.Marshal(mp)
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
		if edit.HasJSON(path, qwenModelAt) {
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

	return &Agent{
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
			cs := qwenCustoms(path)
			if !slices.ContainsFunc(cs, func(c qwenCustom) bool { return c.ours }) {
				return nil
			}
			pick := ""
			name, base := qwenModelOf(path)
			if c := qwenFind(cs, name, base); c != nil && c.ours {
				pick = c.id
			}
			return setProviders(true, pick)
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
					if err := setProviders(true, ref); err != nil {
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
				return setProviders(false, "")
			},
			Options: func(cur map[string]string) []Option {
				return withVia(qwenOwnOptions(path, key1x(), at.v1(), cur["model"]), "qwen", magpieID+"/")
			},
		}},
	}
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
