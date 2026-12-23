package agent

// Kimi Code, Moonshot's kimi CLI, keeps its settings in config.toml — the
// new one's (TypeScript, 2.x) in ~/.kimi-code ($KIMI_CODE_HOME), the old
// Python kimi-cli's in ~/.kimi ($KIMI_SHARE_DIR), in the same shape (see
// KimiDir): the model sessions start with as default_model, a key
// of its [models."<key>"] tables, each naming a [providers.<name>] table and
// the model to ask it for. magpie adds itself as the provider "magpie" (the
// gateway, spoken to as Kimi's own chat completions, so the thinking goes
// both ways as reasoning_content) and one model table per catalog model,
// keyed "magpie/<provider>/<model>", so the catalog joins Kimi's /model
// picker. The default the user had is stashed and put back when magpie steps
// out. Kimi refuses a config whose default_model or a model's provider is
// missing, so all of a change is one write (edit.Once).

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/yetone/magpie/internal/edit"
)

// kimiModelTable is the header prefix of every model table magpie writes.
var kimiModelTable = `models."` + magpieID + "/"

// kimiContext is what Kimi is told of a model whose context magpie doesn't
// know: it has to be told one, and compacts as it nears it.
const kimiContext = 128000

// KimiDir is the folder Kimi Code keeps its config.toml in, and whether it is
// the old kimi-cli's. kimi-cli (1.50 on) hands over to the new Kimi Code,
// which reads only ~/.kimi-code: it offers to copy ~/.kimi's config over
// when it first starts, and once that's done never reads ~/.kimi again, so a
// model written there is one it never sees (#290). ~/.kimi is kimi-cli's only where
// the new one isn't: no ~/.kimi-code, nor $KIMI_CODE_HOME.
func KimiDir(home string) (dir string, legacy bool) { return kimiDir(here(home)) }

// kimiDir is KimiDir at a place: in a WSL distro its variables aren't
// read, and a stopped one's is ~/.kimi-code until it is looked at.
func kimiDir(at place) (dir string, legacy bool) {
	if d := at.getenv("KIMI_CODE_HOME"); d != "" {
		return d, false
	}
	code := at.join(".kimi-code")
	if at.isDir(code) {
		return code, false
	}
	if d := at.getenv("KIMI_SHARE_DIR"); d != "" {
		return d, true
	}
	if d := at.join(".kimi"); at.isDir(d) {
		return d, true
	}
	return code, false
}

// kimiModelTables are magpie's model tables; the new Kimi Code is told of
// tool calling too, which kimi-cli has no word for and refuses. wrote is
// what magpie wrote in them last (kimiOwn), and the tables come back with
// what this write puts there. refs are the models it must have a table of
// besides (sharedModelsWith).
func kimiModelTables(path string, legacy bool, wrote map[string]map[string]string, refs ...string) ([]edit.Table, map[string]map[string]string) {
	var out []edit.Table
	now := map[string]map[string]string{}
	names, _ := edit.TOMLTables(path)
	for _, m := range sharedModelsWith("kimi", refs...) {
		name := "models." + strconv.Quote(magpieID+"/"+m.ID)
		ctx := m.Context
		if ctx <= 0 {
			ctx = unknownWindow(kimiContext)
		}
		var was map[string]string
		if slices.Contains(names, name) {
			was, _ = edit.GetTOMLTable(path, name)
		}
		kvs := []edit.KV{
			{Path: "provider", Value: magpieID},
			{Path: "model", Value: m.ID},
			{Path: "max_context_size", Value: ctx},
		}
		// the name Kimi's /model picker and status line show (kimi-cli 1.37
		// on; one before ignores it), else the model's id
		mine := ""
		if m.Name != m.ID {
			mine = m.Name
		}
		if v, by := kimiOwn(was, wrote[name], "display_name", mine); v != "" {
			kvs = append(kvs, edit.KV{Path: "display_name", Value: v})
			if by {
				setWrote(now, name, "display_name", v)
			}
		}
		var caps []string
		if len(m.Efforts) > 0 || !legacy && m.AlwaysThinks {
			caps = append(caps, strconv.Quote("thinking"))
		}
		// what Kimi Code's own provider says of a Kimi Code plan model
		// from the same list (packages/oauth managed-kimi-code.ts,
		// capabilitiesForModel): one that always thinks has no thinking
		// switch, and one that loads tools mid-conversation does with
		// Kimi Code's tool select on. video_in is left out: Kimi Code
		// uploads a video to its provider's /files and sends the ms://
		// id, which magpie's gateway has no route for (#4485)
		if !legacy && m.AlwaysThinks {
			caps = append(caps, strconv.Quote("always_thinking"))
		}
		if m.Images {
			caps = append(caps, strconv.Quote("image_in"))
		}
		if !legacy {
			caps = append(caps, strconv.Quote("tool_use"))
		}
		if !legacy && m.DynamicTools {
			caps = append(caps, strconv.Quote("dynamically_loaded_tools"))
		}
		if len(caps) > 0 {
			kvs = append(kvs, edit.KV{Path: "capabilities", Value: edit.Raw("[" + strings.Join(caps, ", ") + "]")})
		}
		if !legacy {
			// the new Kimi Code's cap on a reply (max_completion_tokens),
			// where magpie knows the model's; kimi-cli has no such key
			if was["max_output_size"] != "" && !kimiInt(was["max_output_size"]) {
				delete(was, "max_output_size")
			}
			mine := ""
			if n := maxTokens(m); n > 0 {
				mine = strconv.Itoa(n)
			}
			if v, by := kimiOwn(was, wrote[name], "max_output_size", mine); v != "" {
				kvs = append(kvs, edit.KV{Path: "max_output_size", Value: edit.Raw(v)})
				if by {
					setWrote(now, name, "max_output_size", v)
				}
			}
			// a default effort set by hand stays while the model has it
			effs, def := kimiEfforts(m.Efforts, m.DefaultEffort, was["default_effort"], wrote[name])
			kvs = append(kvs, effs...)
			if def != "" {
				setWrote(now, name, "default_effort", def)
			}
		}
		out = append(out, edit.Table{Name: name, KVs: kvs})
	}
	return out, now
}

// kimiOwn is the value of key in one of magpie's model tables: one the user
// set there themselves (was, other than what magpie wrote last) stays,
// else magpie's own (mine, "" for none), and by says it is magpie's.
func kimiOwn(was, wrote map[string]string, key, mine string) (v string, by bool) {
	if v, ok := was[key]; ok && v != "" && v != wrote[key] {
		return v, false
	}
	return mine, mine != ""
}

// kimiInt reports whether v, a value as edit.GetTOMLTable reads it, is a
// TOML integer, which is all Kimi Code takes for a size.
func kimiInt(v string) bool {
	_, err := strconv.Atoi(strings.ReplaceAll(v, "_", ""))
	return err == nil
}

func setWrote(m map[string]map[string]string, table, key, v string) {
	if m[table] == nil {
		m[table] = map[string]string{}
	}
	m[table][key] = v
}

// kimiWroteKey is where the stash keeps what magpie last wrote in its model
// tables of the config at path, as JSON: {table: {key: value}}.
func kimiWroteKey(path string) string { return "kimi:" + path + ":wrote" }

func kimiWrote(path string) map[string]map[string]string {
	out := map[string]map[string]string{}
	if v := stashShared()[kimiWroteKey(path)]; v != "" {
		json.Unmarshal([]byte(v), &out)
	}
	return out
}

// kimiEfforts are a thinking model's levels for the new Kimi Code's
// thinking picker (#333): support_efforts, and default_effort, as Kimi
// Code takes for its own models (else it starts on the middle one): the
// one the model's list says it thinks at (vendor, Kimi Code's
// think_efforts default_effort, max on K2.8), else high where the model
// has it. Without them it offers thinking on or off only and asks for no
// level at all. none is left out: Kimi Code's own off turns thinking off.
// kimi-cli has neither key. was is the table's default_effort now and
// wrote what magpie wrote in the table last (kimiOwn): one set by hand
// stays while the model has it. def is magpie's own default, "" when the
// table keeps the user's.
func kimiEfforts(efforts []string, vendor, was string, wrote map[string]string) (kvs []edit.KV, def string) {
	var levels, quoted []string
	for _, e := range efforts {
		if e != "none" {
			levels = append(levels, e)
			quoted = append(quoted, strconv.Quote(e))
		}
	}
	if len(levels) == 0 {
		return nil, ""
	}
	kvs = []edit.KV{{Path: "support_efforts", Value: edit.Raw("[" + strings.Join(quoted, ", ") + "]")}}
	mine := ""
	if slices.Contains(levels, vendor) {
		mine = vendor
	} else if slices.Contains(levels, "high") {
		mine = "high"
	}
	// high in a table magpie kept no record of is the one it wrote before
	// it kept one (it wrote high on every model that had it)
	if _, ok := wrote["default_effort"]; !ok && was == "high" {
		was = ""
	}
	v, by := kimiOwn(map[string]string{"default_effort": was}, wrote, "default_effort", mine)
	if !by && !slices.Contains(levels, v) {
		v, by = mine, mine != ""
	}
	if v == "" {
		return kvs, ""
	}
	kvs = append(kvs, edit.KV{Path: "default_effort", Value: v})
	if by {
		def = v
	}
	return kvs, def
}

func kimi(home string) *Agent { return kimiIn(here(home)) }

// kimiProvider writes magpie's keys into its provider table, each in place
// when the table is there, so the rest of it stays: custom_headers, env or a
// default_model the user set on it (Kimi Code's ProviderConfig,
// packages/agent-core-v2/src/app/kosongConfig/configSection.ts), which a
// table written afresh dropped on every sync (#2030).
func kimiProvider(path, table string, kvs ...edit.KV) error {
	if t, err := edit.GetTOMLTable(path, table); err != nil || t == nil {
		return edit.SetTOMLTable(path, table, kvs...)
	}
	for _, kv := range kvs {
		if err := edit.SetTOMLKey(path, table, kv.Path, kv.Value); err != nil {
			return err
		}
	}
	return nil
}

// kimiIn is Kimi Code at a place: this machine's home, or a WSL distro's
// (see wsl.go), its provider naming the gateway as it reaches it from there.
func kimiIn(at place) *Agent {
	dir, legacy := kimiDir(at)
	path := filepath.Join(dir, "config.toml")
	key := "kimi:" + path + ":default_model"
	get := func() string { v, _ := edit.GetTOMLTop(path, "default_model"); return v }
	providerTable := "providers." + magpieID
	// addMagpie puts magpie's tables in file, the config in onceThen, that
	// of on among them: the model sessions start on, unless the gateway
	// refuses it (sharedModelsWith)
	addMagpie := func(file string, then func(func()), on string) error {
		// magpie's tables a magpie before 0.1.5239 left after another
		// tool's block at the end (moshi-hook's), before it, once
		if err := edit.LiftTOMLTables(file, []string{providerTable, kimiSecondary, kimiSecondary + ".models"}, []string{kimiModelTable}); err != nil {
			return err
		}
		if err := kimiProvider(file, providerTable,
			edit.KV{Path: "type", Value: "kimi"},
			edit.KV{Path: "base_url", Value: at.v1()},
			edit.KV{Path: "api_key", Value: at.gwKey()},
		); err != nil {
			return err
		}
		last := kimiWrote(path)
		tables, wrote := kimiModelTables(file, legacy, last, on)
		name := "models." + strconv.Quote(magpieID+"/"+on)
		kept, err := keepUnsure("kimi", on, file, tables, name)
		if err != nil {
			return err
		}
		if m, ok := last[name]; ok && kept {
			wrote[name] = m
		}
		if !legacy {
			// a model gone from the catalog out of the subagents' first:
			// Kimi refuses a pool naming a model it doesn't have
			names := map[string]bool{}
			for _, t := range tables {
				if k, err := strconv.Unquote(strings.TrimPrefix(t.Name, "models.")); err == nil {
					names[k] = true
				}
			}
			if err := kimiPruneSecondary(file, func(k string) bool { return names[k] }, kimiSecStashed(path)); err != nil {
				return err
			}
		}
		then(func() {
			b, _ := json.Marshal(wrote)
			stash(map[string]string{kimiWroteKey(path): string(b)})
		})
		return edit.SetTOMLTables(file, []string{kimiModelTable}, tables)
	}
	// setDefault sets default_model in file, or takes it out for ""
	setDefault := func(file, v string) error {
		if v == "" {
			return edit.DelTOMLTop(file, "default_model")
		}
		return edit.SetTOMLTop(file, edit.KV{Path: "default_model", Value: v})
	}
	// writeMagpie is addMagpie as one write, with the model sessions start
	// on, unless it's ""
	writeMagpie := func(on, lead string) error {
		return onceThen(path, func(file string, then func(func())) error {
			if err := addMagpie(file, then, on); err != nil || lead == "" {
				return err
			}
			return setDefault(file, lead)
		})
	}
	// dropMagpie takes magpie out in one write, and leaves lead, "" for
	// none, as the model sessions start on
	dropMagpie := func(lead string) error {
		return onceThen(path, func(file string, then func(func())) error {
			if lead != get() {
				if err := setDefault(file, lead); err != nil {
					return err
				}
			}
			if !legacy {
				// magpie's models out of the subagents' too, the model
				// they had back
				if err := kimiPruneSecondary(file, func(string) bool { return false }, kimiSecStashed(path)); err != nil {
					return err
				}
				then(func() { forget(kimiSecStashKey(path)) })
			}
			if err := edit.SetTOMLTables(file, []string{kimiModelTable}, nil); err != nil {
				return err
			}
			then(func() { forget(kimiWroteKey(path)) })
			return edit.DelTOMLTable(file, providerTable)
		})
	}
	// ownModel reports whether Kimi has a model of the user's by this key
	ownModel := func(k string) bool {
		t, err := kimiModelTableForKey(path, k)
		return err == nil && t != nil
	}
	// joined: magpie's provider is in the config, whichever model the
	// sessions start on. Kimi Code's /model lists the user's own models
	// beside magpie's, so a lead of their own (kimi-code/k3.1-pro), picked
	// there or on the Agents page, leaves Kimi Code connected, as Hermes
	// (yingxianyu on X: the pick turned its switch off by itself)
	joined := func(file string) bool {
		t, err := edit.GetTOMLTable(file, providerTable)
		return err == nil && t != nil
	}
	// leads is the model of magpie's sessions start on, "" for any other
	leads := func() string {
		if v := get(); usesMagpie(v) {
			return strings.TrimPrefix(v, magpieID+"/")
		}
		return ""
	}
	// the footer's quota (kimi_statusline.go), taken out with magpie
	statusField := kimiStatusField(at, dir, legacy)
	a := &Agent{
		Telemetry: kimiTelemetry(at, path),
		ID:        "kimi", Name: "Kimi Code", Icon: "kimi", Aliases: []string{"kimi-code", "kimi-cli"}, Spelled: prefixed,
		// kimi-cli (Python) says KimiCLI/…; Kimi Code 2.x, kimi-code-cli/…
		// (jiabubu on Discord: its requests showed the raw name)
		UA:  []string{"kimicli", "kimi-code-cli"},
		Bin: "kimi", Dir: dir, Path: path,
		ListOnly: true,
		Sync: func() error {
			t, err := edit.GetTOMLTable(path, providerTable)
			if err != nil {
				return err
			}
			// on magpie's model with its provider gone: that is what it lost
			on := leads()
			if t == nil && on == "" {
				return nil
			}
			return writeMagpie(on, "")
		},
		Joined: func() bool { return joined(path) },
		// Disconnect on a lead of the user's own takes magpie out and
		// leaves the lead; one of magpie's goes back by the model field
		Unwire: func() error {
			if !joined(path) || usesMagpie(get()) {
				return nil
			}
			return dropMagpie(get())
		},
		Notice: func() string {
			if Running(`(^|/)kimi( |$)`, `(^|/)kimi-cli( |$)`) {
				return kimiNotice(legacy).String()
			}
			return ""
		},
		Check: func() string {
			v := get()
			if !usesMagpie(v) {
				return ""
			}
			m, err := kimiModelTableForKey(path, v)
			if err != nil {
				return err.Error()
			}
			if m == nil {
				return modelGone("kimi", "Kimi Code", v, path, leads())
			}
			t, err := edit.GetTOMLTable(path, providerTable)
			if err != nil {
				return err.Error()
			}
			if t == nil {
				return "Kimi Code's [" + providerTable + "] (config.toml) is gone, so it no longer reaches magpie"
			}
			return wiringOff("Kimi Code", path, func(k string) (string, bool) { v, ok := t[k]; return v, ok },
				"base_url", at.v1(), "api_key", at.gwKey())
		},
		Fields: append([]Field{{
			Key: "model", Label: "model",
			Get: get,
			Set: func(v string) error {
				cur := get()
				if ref, ok := strings.CutPrefix(v, magpieID+"/"); ok {
					if refused("kimi", ref) {
						return unserved("Kimi Code", ref)
					}
					if !usesMagpie(cur) {
						stash(map[string]string{key: cur})
					}
					return writeMagpie(ref, v)
				}
				if v != "" {
					// one of the user's own: the lead alone moves, magpie's
					// models stay in /model beside it (joined)
					return setDefault(path, v)
				}
				// Default: Kimi Code as installed, magpie out
				was := unstash(key)
				if usesMagpie(cur) {
					// back to the default the user had, if Kimi still has it
					if was != "" && !usesMagpie(was) && ownModel(was) {
						v = was
					}
				} else if ownModel(cur) {
					// on a lead of the user's own (Disconnect too): it stays
					v = cur
				}
				return dropMagpie(v)
			},
			Options: func(cur map[string]string) []Option {
				return withVia(kimiOwnOptions(path, cur["model"]), "kimi", magpieID+"/")
			},
		}, kimiThinkingField(path, legacy, at.cold)}, kimiSubagents(path, legacy, at.cold, joined, func(file string, then func(func())) error { return addMagpie(file, then, leads()) })...),
	}
	if legacy {
		return atomic(a, path)
	}
	a.Fields = append(a.Fields, statusField)
	unwire := a.Unwire
	a.Unwire = func() error {
		if err := unwire(); err != nil {
			return err
		}
		return statusField.Set("")
	}
	return atomic(a, path, filepath.Join(dir, "tui.toml"))
}

// kimiThinkingField is the thinking level Kimi Code starts its sessions
// at (@apple_test_src on X: every other agent had one). The new Kimi Code
// keeps it in [thinking] (packages/agent-core-v2's ThinkingConfigSchema):
// enabled = false for off, else effort, the level its own /model saves
// beside default_model (persistModelSelection, thinkingEffortToConfig);
// with neither it starts each model at the model's default_effort. A level
// the model doesn't have starts it at its default too. kimi-cli has only
// thinking on or off, its top-level default_thinking. A stopped WSL
// distro's (cold) levels are the common ones: reading its config would
// start it again (#3896).
func kimiThinkingField(path string, legacy, cold bool) Field {
	if legacy {
		return Field{
			Key: "effort", Label: "thinking",
			Get: func() string {
				switch v, _ := edit.GetTOMLTop(path, "default_thinking"); v {
				case "true":
					return "on"
				case "false":
					return "off"
				}
				return ""
			},
			Set: func(v string) error {
				if v == "" {
					return edit.DelTOMLTop(path, "default_thinking")
				}
				return edit.SetTOMLTop(path, edit.KV{Path: "default_thinking", Value: v != "off"})
			},
			Options: func(map[string]string) []Option { return static("off", "on") },
		}
	}
	return Field{
		Key: "effort", Label: "thinking",
		Get: func() string {
			t, _ := edit.GetTOMLTable(path, "thinking")
			if t["enabled"] == "false" {
				return "off"
			}
			return t["effort"]
		},
		Set: func(v string) error {
			switch v {
			case "":
				return edit.Once(path, func(file string) error {
					if err := edit.DelTOMLKey(file, "thinking", "effort"); err != nil {
						return err
					}
					return edit.DelTOMLKey(file, "thinking", "enabled")
				})
			case "off":
				// as Kimi Code's own off: the level stays for the next on
				return edit.SetTOMLKey(path, "thinking", "enabled", false)
			}
			return edit.Once(path, func(file string) error {
				if err := edit.SetTOMLKey(file, "thinking", "enabled", true); err != nil {
					return err
				}
				return edit.SetTOMLKey(file, "thinking", "effort", v)
			})
		},
		Options: func(cur map[string]string) []Option {
			if cold {
				return static(kimiCommonLevels...)
			}
			return kimiThinkingOptions(path, cur["model"])
		},
	}
}

// kimiCommonLevels are the levels offered for a model whose own aren't known.
var kimiCommonLevels = []string{"off", "low", "medium", "high"}

// kimiThinkingOptions are the levels Kimi Code offers for model, the key
// of a model table in its config at path: off, then its support_efforts
// (its [overrides]' when they say), Default being the model's
// default_effort; off alone for a model that thinks with no levels, and
// none for one that doesn't think. A model the config doesn't describe
// (Kimi Code's own sign-in's, from its catalog) gets the common levels.
func kimiThinkingOptions(path, model string) []Option {
	type levels struct {
		Capabilities   []string `toml:"capabilities"`
		SupportEfforts []string `toml:"support_efforts"`
		DefaultEffort  string   `toml:"default_effort"`
	}
	var doc struct {
		Models map[string]struct {
			levels
			Overrides *levels `toml:"overrides"`
		} `toml:"models"`
	}
	b, err := edit.Read(path)
	if err != nil || edit.UnmarshalTOML(b, &doc) != nil {
		return static(kimiCommonLevels...)
	}
	m, ok := doc.Models[model]
	if !ok {
		return static(kimiCommonLevels...)
	}
	efforts, def, caps := m.SupportEfforts, m.DefaultEffort, m.Capabilities
	if o := m.Overrides; o != nil {
		if o.SupportEfforts != nil {
			efforts = o.SupportEfforts
		}
		if o.DefaultEffort != "" {
			def = o.DefaultEffort
		}
		if o.Capabilities != nil {
			caps = o.Capabilities
		}
	}
	if len(efforts) == 0 && !slices.Contains(caps, "thinking") && !slices.Contains(caps, "always_thinking") {
		return nil
	}
	var out []Option
	if slices.Contains(efforts, def) {
		out = append(out, Option{Value: "", Note: "Kimi Code's default for the model: " + def, Takes: def})
	}
	if !slices.Contains(caps, "always_thinking") {
		out = append(out, Option{Value: "off"})
	}
	return append(out, static(efforts...)...)
}

// kimiOwnOptions are the models of the user's own in Kimi's config: its
// Kimi Code sign-in's and any provider they added, and the current one.
// Each is Direct: Kimi Code asks its vendor for it itself, so its requests
// never reach magpie or its Routing page (yingxianyu on X: a lead on
// Kimi Code's own K3 Pro was missing there while the subagents on
// magpie's showed).
func kimiOwnOptions(path, cur string) []Option {
	tables, _ := edit.TOMLTables(path)
	seen := map[string]bool{}
	var out []Option
	for _, t := range tables {
		k, ok := kimiModelKey(t)
		if !ok {
			continue
		}
		if seen[k] || strings.HasPrefix(k, magpieID+"/") {
			continue
		}
		seen[k] = true
		m, _ := edit.GetTOMLTable(path, t)
		icon := modelIcon("", m["model"])
		if icon == "" && strings.Contains(m["provider"], "kimi") {
			icon = "kimi"
		}
		out = append(out, Option{Value: k, Icon: icon, Direct: kimiDirect(path, m["provider"])})
	}
	if cur != "" && !seen[cur] && !strings.HasPrefix(cur, magpieID+"/") {
		out = append([]Option{{Value: cur, Icon: modelIcon("", cur), Direct: "Kimi"}}, out...)
	}
	return group("Kimi Code", out)
}

// kimiDirect names who a model of the user's own goes to: Kimi for Kimi
// Code's sign-in (managed:kimi-code) or a provider with no base_url of its
// own, else the host of the provider's base_url.
func kimiDirect(path, prov string) string {
	if prov == "" || strings.HasPrefix(prov, "managed:") {
		return "Kimi"
	}
	name := prov
	if strings.Trim(name, "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789_-") != "" {
		name = strconv.Quote(name)
	}
	p, _ := edit.GetTOMLTable(path, "providers."+name)
	if h := hostOf(p["base_url"]); h != "" {
		return h
	}
	return "Kimi"
}

// kimiModelKey decodes one model key, rejecting nested tables.
func kimiModelKey(table string) (string, bool) {
	k, ok := strings.CutPrefix(table, "models.")
	if !ok {
		return "", false
	}
	if u, err := strconv.Unquote(k); err == nil {
		return u, true
	}
	if len(k) >= 2 && k[0] == '\'' && k[len(k)-1] == '\'' {
		k = k[1 : len(k)-1]
		return k, !strings.Contains(k, "'")
	}
	return k, k != "" && !strings.ContainsAny(k, ".\"'")
}

func kimiModelTableForKey(path, key string) (map[string]string, error) {
	tables, err := edit.TOMLTables(path)
	if err != nil {
		return nil, err
	}
	for _, table := range tables {
		if decoded, ok := kimiModelKey(table); ok && decoded == key {
			return edit.GetTOMLTable(path, table)
		}
	}
	return nil, nil
}

// what kimi says after a change (notice.go). kimi-cli reads config.toml at
// start-up. Kimi Code 2.x watches it and reloads it, so an open session takes
// new models at once, but the model picker of its web and desktop app is
// read again only when Settings › Providers is opened again (jiabubu: a
// stale picker's pick said "is not configured in config.toml").
var (
	noticeKimi        = newNotice("Kimi Code reads its settings at start-up — restart open kimi sessions to use this.")
	noticeKimiCode    = newNotice("Kimi Code reads this as it runs; in its web or desktop app, reopen Settings › Providers or reload the page to see new models.")
	noticeWSLKimi     = newNotice("{agent} in WSL {distro} reads its settings at start-up — restart open kimi sessions to use this.")
	noticeWSLKimiCode = newNotice("{agent} in WSL {distro} reads this as it runs; in its web or desktop app, reopen Settings › Providers or reload the page to see new models.")
)

// kimiNotice is the advice after a change for kimi-cli (legacy) or Kimi
// Code 2.x.
func kimiNotice(legacy bool) notice {
	if legacy {
		return noticeKimi
	}
	return noticeKimiCode
}

// kimiWSLNotice is kimiNotice for Kimi in a WSL distro.
func kimiWSLNotice(at place) notice {
	if _, legacy := kimiDir(at); legacy {
		return noticeWSLKimi
	}
	return noticeWSLKimiCode
}
