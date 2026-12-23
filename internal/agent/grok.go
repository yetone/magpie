package agent

// Grok Build, xAI's grok CLI, keeps its settings in ~/.grok/config.toml (or
// $GROK_HOME's): the model new sessions start with under [models] default,
// and models of the user's own as [model."<id>"] tables. magpie adds one
// such table per catalog model, named "magpie/<provider>/<model>", pointing
// at the gateway with magpie's own key — a model with no key of its own
// would be sent the user's xAI sign-in — so the catalog joins Grok's own
// models in its /model picker.
//
// A signed-in Grok also takes remote "campaign" patches from xAI, applied
// above config.toml, and a launch campaign sets models.default (September
// 2026's grok-4.7-launch did): a default picked in magpie was ignored and
// every new session started on the campaign's model. So a default picked
// here turns campaigns off ([features] campaigns = false), and clearing it
// gives them back.

import (
	"encoding/json"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// grokEfforts are the reasoning efforts Grok knows.
var grokEfforts = []string{"none", "minimal", "low", "medium", "high", "xhigh", "max"}

// grokModelTable is the header prefix of every table magpie writes.
var grokModelTable = `model."` + magpieID + "/"

// grokModelTables are magpie's model tables for agent (Grok Build, or Kigi,
// which reads the same tables), for one that reaches the gateway's /v1 at
// v1, with the context_window and the auto_compact_threshold_percent magpie
// gives each model (by its catalog id), which the caller stashes. A value
// the user set in a table themselves (grokOwnWindow, grokOwnPercent: had is
// what the tables hold now, wrote and wrotePct what magpie last gave them)
// stays as they set it.
//
// Each table's key names agent (agentKeyAt). Grok Build 2.0's unified
// channel runs its turns in an agent host of Cursor's local loop
// (xai-grok-agent-host.cjs --local-loop), which reaches the gateway with a
// User-Agent beginning "Cursor" and Cursor's tool names; on magpie's plain
// key the gateway took those turns for Cursor Private Inference's (#8838,
// xxm459259 on X). The key is read before the User-Agent (agentOf).
//
// refs are the models it must have a table of besides (sharedModelsWith).
func grokModelTables(agent, v1, prefix string, had grokHad, wrote, wrotePct map[string]int, refs ...string) ([]edit.Table, map[string]int, map[string]int) {
	var out []edit.Table
	st, gave, gavePct := settings.Load().ForAgent(agent), map[string]int{}, map[string]int{}
	for _, m := range sharedModelsWith(agent, refs...) {
		kvs := []edit.KV{
			{Path: "model", Value: m.ID},
			{Path: "name", Value: m.Name},
			{Path: "base_url", Value: prefix + v1},
			{Path: "api_key", Value: agentKeyAt(agent, v1)},
			{Path: "api_backend", Value: grokBackend(m)},
		}
		window := 0
		if c := m.Context; c > 0 {
			gave[m.ID], window = c, c
			if n, ok := grokOwnWindow(m, c, had.windows, wrote); ok {
				window = n
			}
			kvs = append(kvs, edit.KV{Path: "context_window", Value: window})
		}
		if p, ok := grokOwnPercent(m, had.percents, wrotePct); ok {
			kvs = append(kvs, edit.KV{Path: "auto_compact_threshold_percent", Value: p})
		} else if p := grokPercentAt(grokCompactAt(st, m), window, st.CompactPercent(agent)); p > 0 && !had.sessionPercent {
			gavePct[m.ID] = p
			kvs = append(kvs, edit.KV{Path: "auto_compact_threshold_percent", Value: p})
		}
		var efforts []string
		for _, e := range grokEfforts { // in Grok's order
			if contains(m.Efforts, e) {
				efforts = append(efforts, strconv.Quote(e))
			}
		}
		if len(efforts) > 0 {
			kvs = append(kvs, edit.KV{Path: "reasoning_efforts", Value: edit.Raw("[" + strings.Join(efforts, ", ") + "]")})
		}
		out = append(out, edit.Table{Name: "model." + strconv.Quote(magpieID+"/"+m.ID), KVs: kvs})
	}
	return out, gave, gavePct
}

// grokCompactAt is where Long conversations has Grok Build compact m, as
// it has Codex and Claude Code (codexcat's rule): the threshold set on the
// model or its provider, else settings' working window on a longer one,
// and the whole window under Full window (uk.jent on Discord: dozens of
// models told 1M, each set to 300K by hand). 0 when m's window isn't
// known.
func grokCompactAt(st settings.Settings, m catalog.Model) int {
	c := m.Context
	if c <= 0 {
		return 0
	}
	if m.Compact > 0 {
		return min(c, m.Compact)
	}
	return st.Working(c)
}

// grokPercent is the auto_compact_threshold_percent that has Grok Build
// compact at tokens on a window of window: 0 (Grok's own default) when it
// compacts at none of it. Grok Build's context_window is the model's
// window, sent to the model and shown as such, and it compacts at a
// percent of it, 85 unless [model.<id>] or [session]
// auto_compact_threshold_percent says otherwise (grok-build's
// resolve_auto_compact_threshold_percent). magpie once wrote the
// threshold as the window, so a 1M model told 300K compacted at 255K and
// never reached 300K (@xiancrong on X). Rounded down, so it never
// compacts later than tokens.
func grokPercent(tokens, window int) int {
	if tokens <= 0 || window <= 0 || tokens >= window {
		return 0
	}
	return max(1, tokens*100/window)
}

// grokPercentAt is grokPercent with the percent of that threshold the
// user picked for the agent (settings.AgentCompactPcts), 0 for none: 65
// under Full window, where the threshold is the whole window, is 65.
func grokPercentAt(tokens, window, pct int) int {
	if pct <= 0 || pct >= 100 || tokens <= 0 || window <= 0 {
		return grokPercent(tokens, window)
	}
	return max(1, min(tokens, window)*pct/window)
}

// grokOwnWindow is a context_window the user set in magpie's table for m
// themselves, which a sync keeps: one other than magpie last gave it. With
// no record of magpie's (wrote nil, a config an older magpie wrote, or a
// model new to the record), one other than the model's whole window, which
// an older magpie wrote, and other than w, which magpie gives it now.
func grokOwnWindow(m catalog.Model, w int, had, wrote map[string]int) (int, bool) {
	n, ok := had[m.ID]
	if !ok || n <= 0 || n == w {
		return 0, false
	}
	if prev, ok := wrote[m.ID]; ok {
		return n, n != prev
	}
	return n, n != m.Context
}

// grokOwnPercent is an auto_compact_threshold_percent the user set in
// magpie's table for m themselves: one other than magpie last gave it, or
// one magpie gave none (a magpie before this one never wrote the key).
func grokOwnPercent(m catalog.Model, had, wrote map[string]int) (int, bool) {
	n, ok := had[m.ID]
	if !ok || n < 0 || n > 100 {
		return 0, false
	}
	if prev, ok := wrote[m.ID]; ok && prev == n {
		return 0, false
	}
	return n, true
}

// grokHad is what the config holds now: each of magpie's model tables'
// context_window and auto_compact_threshold_percent by catalog id, and
// whether [session] sets auto_compact_threshold_percent, the user's for
// every model, which magpie's per-model one would win over.
type grokHad struct {
	windows, percents map[string]int
	urls              map[string]string
	sessionPercent    bool
}

// grokWindowsIn is the context_window of each of magpie's model tables in
// the config at path, by catalog id.
func grokWindowsIn(path string) (map[string]int, error) {
	had, err := grokHadIn(path)
	return had.windows, err
}

// grokHadIn reads grokHad from the config at path. A config that isn't
// there has none; one that doesn't parse is an error, so a sync writes
// nothing over it.
func grokHadIn(path string) (grokHad, error) {
	var had grokHad
	b, err := edit.Read(path)
	if err != nil || b == nil {
		return had, err
	}
	return grokHadOf(b)
}

// grokHadOf is grokHad of a config's bytes.
func grokHadOf(b []byte) (grokHad, error) {
	var had grokHad
	var doc struct {
		Model   map[string]map[string]any `toml:"model"`
		Session map[string]any            `toml:"session"`
	}
	if err := edit.UnmarshalTOML(b, &doc); err != nil {
		return had, err
	}
	_, had.sessionPercent = doc.Session["auto_compact_threshold_percent"]
	had.windows, had.percents = map[string]int{}, map[string]int{}
	had.urls = map[string]string{}
	for name, t := range doc.Model {
		id, ok := strings.CutPrefix(name, magpieID+"/")
		if !ok {
			continue
		}
		if u, ok := t["base_url"].(string); ok {
			had.urls[id] = u
		}
		if n, ok := t["context_window"].(int64); ok {
			had.windows[id] = int(n)
		}
		if n, ok := t["auto_compact_threshold_percent"].(int64); ok {
			had.percents[id] = int(n)
		}
	}
	return had, nil
}

// grokBackend is the api_backend a model of magpie's is asked on: the API
// its provider serves it on natively, so the gateway relays what Grok sent
// as it is instead of translating Chat Completions. Grok Build takes
// "chat_completions" (its default), "responses" and "messages" (Anthropic
// Messages) on each [model.*] table, and sends each to base_url's
// /chat/completions, /responses or /messages, so the one /v1 serves all
// three. A model whose native API is Chat or not known stays on Chat.
func grokBackend(m catalog.Model) string {
	switch {
	case slices.Contains(m.APIs, string(provider.Responses)):
		return "responses"
	case slices.Contains(m.APIs, string(provider.Anthropic)):
		return "messages"
	}
	return "chat_completions"
}

func grok(home string) *Agent { return grokIn(here(home)) }

// grokIn is Grok Build at a place: this machine's home, or a WSL distro's
// (see wsl.go), where GROK_HOME isn't read and its models name the gateway
// as the distro reaches it.
func grokIn(at place) *Agent {
	return grokLikeIn(grokBuild, at)
}

// grokKind is an agent that keeps Grok Build's config.toml: Grok Build
// itself, or a fork of it (Kigi) with a home and a name of its own.
type grokKind struct {
	id, name, icon string
	aliases, ua    []string
	// env names the home it is moved to, else dir under the user's home
	env, dir string
	// proc is the pattern of its running process (Running), and notice
	// what it says after a change while one runs
	proc   string
	notice notice
	// options are its own models and magpie's, for the model field
	options func(dir, path, cur string) []Option
}

var grokBuild = grokKind{
	// Grok Build CLI, not Grok Build: the row configures ~/.grok/config.toml
	// for xAI's grok CLI, not the official Grok Build desktop app (#10255)
	id: "grok", name: "Grok Build CLI", icon: "xai",
	aliases: []string{"grok-build", "grok-cli"},
	ua:      []string{"grok-shell", "grok-pager", "xai-grok-build"}, // grok-pager: its terminal front end
	env:     "GROK_HOME", dir: ".grok",
	proc: `(^|/)grok( |$)`, notice: noticeGrok,
	options: func(dir, path, cur string) []Option {
		// magpie's rows for the account Grok Build is signed in
		// to are its own models a second time: they fold into
		// one row (Fate on Discord: grokbuild 在登录态下会加载重复的模型)
		return joinedVia(grokOwnOptions(dir, path, cur), grokVia(), [2]string{"grok same", dir + "\x00" + path})
	},
}

// grokLikeIn is the agent of kind k at a place.
func grokLikeIn(k grokKind, at place) *Agent {
	dir := at.getenv(k.env)
	if dir == "" {
		dir = at.join(k.dir)
	}
	path := filepath.Join(dir, "config.toml")
	getIn := func(file, k string) (string, error) {
		models, err := edit.GetTOMLTable(file, "models")
		return models[k], err
	}
	get := func(k string) (string, error) { return getIn(path, k) }
	wired := func() (bool, error) {
		tables, err := edit.TOMLTables(path)
		if err != nil {
			return false, err
		}
		for _, t := range tables {
			if strings.HasPrefix(t, grokModelTable) {
				return true, nil
			}
		}
		return false, nil
	}
	// keyWindows and keyPercents are the context_window and
	// auto_compact_threshold_percent magpie last gave each of its models, so
	// one the user set by hand since is told from it and kept
	keyWindows, keyPercents := k.id+":"+path+":windows", k.id+":"+path+":percents"
	// writeMagpie, dropMagpie, titlesFollow, ownDefault and setModel are
	// each some of one change's edits of file, the config in onceThen.

	// writeMagpie writes magpie's tables, that of on among them: the
	// default, unless the gateway refuses it (sharedModelsWith)
	writeMagpie := func(file string, then func(func()), on string) error {
		had, err := grokHadIn(file)
		if err != nil {
			return err
		}
		var wrote, wrotePct map[string]int
		shared := stashShared()
		saved, savedPct := shared[keyWindows], shared[keyPercents]
		if saved != "" {
			json.Unmarshal([]byte(saved), &wrote)
		}
		if savedPct != "" {
			json.Unmarshal([]byte(savedPct), &wrotePct)
		}
		tables, gave, gavePct := grokModelTables(k.id, at.v1(), grokPrefix(at, had), had, wrote, wrotePct, strings.TrimPrefix(on, magpieID+"/"))
		ref := strings.TrimPrefix(on, magpieID+"/")
		kept, err := keepUnsure(k.id, ref, file, tables, "model."+strconv.Quote(on), "base_url", "api_key")
		if err != nil {
			return err
		}
		if n, ok := wrote[ref]; ok && kept {
			gave[ref] = n
		}
		if n, ok := wrotePct[ref]; ok && kept {
			gavePct[ref] = n
		}
		put := map[string]string{}
		if !maps.Equal(gave, wrote) || saved == "" {
			b, _ := json.Marshal(gave)
			put[keyWindows] = string(b)
		}
		if !maps.Equal(gavePct, wrotePct) || savedPct == "" {
			b, _ := json.Marshal(gavePct)
			put[keyPercents] = string(b)
		}
		if len(put) > 0 {
			then(func() { stash(put) })
		}
		return edit.SetTOMLTables(file, []string{grokModelTable}, tables)
	}
	dropMagpie := func(file string, then func(func())) error {
		then(func() { forget(keyWindows, keyPercents) })
		return edit.SetTOMLTables(file, []string{grokModelTable}, nil)
	}
	// keyTitles is the [models] session_summary magpie last wrote, so one
	// the user set themselves is told from it and kept
	keyTitles := k.id + ":" + path + ":titles"
	// titlesFollow has Grok title its sessions with model, the default the
	// user picked, while that is one of magpie's. Grok asks its
	// session_summary model, grok-4.6 unless set, for every session's title
	// at the endpoint of the model it runs, so on magpie's gateway, with
	// magpie's key: a pick of one model showed grok-4.6's provider on the
	// Routing page beside it (ShuShu on Discord). Any other default takes
	// back the line magpie wrote, and a session_summary of the user's own
	// is never written over.
	titlesFollow := func(file string, then func(func()), model string) error {
		cur, err := getIn(file, "session_summary")
		if err != nil {
			return err
		}
		wrote := stashShared()[keyTitles]
		if cur != "" && cur != wrote {
			if wrote != "" {
				then(func() { forget(keyTitles) })
			}
			return nil
		}
		// one of magpie's that has its table: Grok asks no model it has no
		// table for at magpie's gateway
		var table map[string]string
		if strings.HasPrefix(model, magpieID+"/") {
			if table, err = edit.GetTOMLTable(file, "model."+strconv.Quote(model)); err != nil {
				return err
			}
		}
		if table == nil {
			if cur != "" {
				if err := edit.DelTOMLKey(file, "models", "session_summary"); err != nil {
					return err
				}
			}
			if wrote != "" {
				then(func() { forget(keyTitles) })
			}
			return nil
		}
		if cur != model {
			if err := edit.SetTOMLKey(file, "models", "session_summary", model); err != nil {
				return err
			}
		}
		if wrote != model {
			then(func() { stash(map[string]string{keyTitles: model}) })
		}
		return nil
	}
	// the default model is the user's, not a campaign's
	ownDefault := func(file string) error {
		features, err := edit.GetTOMLTable(file, "features")
		if err != nil || features["campaigns"] == "false" {
			return err
		}
		return edit.SetTOMLKey(file, "features", "campaigns", false)
	}
	// the efforts of a model through magpie, as its catalog entry has them
	efforts := func(model string) []string {
		ref, ok := strings.CutPrefix(model, magpieID+"/")
		if !ok {
			return nil
		}
		return catalog.Efforts(sharedModelsWith(k.id, ref), ref) // only read
	}
	// setModel makes v the default model, "" what Grok starts on by itself
	setModel := func(file string, then func(func()), v string) error {
		if v == "" {
			if err := edit.DelTOMLKey(file, "models", "default"); err != nil {
				return err
			}
			if err := edit.DelTOMLKey(file, "features", "campaigns"); err != nil {
				return err
			}
			if err := titlesFollow(file, then, ""); err != nil {
				return err
			}
			return dropMagpie(file, then)
		}
		if strings.HasPrefix(v, magpieID+"/") {
			if err := writeMagpie(file, then, v); err != nil {
				return err
			}
		} else if err := dropMagpie(file, then); err != nil {
			return err
		}
		e, err := getIn(file, "default_reasoning_effort")
		if err != nil {
			return err
		}
		if e != "" {
			// a model without the chosen effort starts at its nearest one
			// (a tie goes up), not at Grok's default: switching to a group
			// of low/medium/high from xhigh keeps high (Creat.wu on Discord)
			if es := efforts(v); es != nil && !contains(es, e) {
				if n := catalog.NearestEffort(e, es); contains(es, n) {
					if err := edit.SetTOMLKey(file, "models", "default_reasoning_effort", n); err != nil {
						return err
					}
				} else if err := edit.DelTOMLKey(file, "models", "default_reasoning_effort"); err != nil {
					return err
				}
			}
		}
		if err := ownDefault(file); err != nil {
			return err
		}
		if err := edit.SetTOMLKey(file, "models", "default", v); err != nil {
			return err
		}
		return titlesFollow(file, then, v)
	}
	a := atomic(&Agent{
		ID: k.id, Name: k.name, Icon: k.icon, Aliases: k.aliases, Spelled: prefixed,
		UA:  k.ua,
		Dir: dir, Path: path,
		Sync: func() error {
			ok, err := wired()
			if err != nil {
				return err
			}
			model, err := get("default")
			if err != nil {
				return err
			}
			// on magpie's model with none of its tables left: they are what
			// it lost
			on := ""
			if usesMagpie(model) {
				on = model
			} else if !ok {
				return nil
			}
			return onceThen(path, func(file string, then func(func())) error {
				if model != "" {
					if err := ownDefault(file); err != nil {
						return err
					}
				}
				if err := writeMagpie(file, then, on); err != nil {
					return err
				}
				return titlesFollow(file, then, model)
			})
		},
		Notice: func() string {
			if Running(k.proc) {
				return k.notice.String()
			}
			return ""
		},
		Check: func() string {
			v, err := get("default")
			if err != nil {
				return err.Error()
			}
			if !usesMagpie(v) {
				return ""
			}
			t, err := edit.GetTOMLTable(path, "model."+strconv.Quote(v))
			if err != nil {
				return err.Error()
			}
			if t == nil {
				return modelGone(k.id, k.name, v, path, strings.TrimPrefix(v, magpieID+"/"))
			}
			// the plain key an older magpie wrote still reaches it; the
			// next sync (magpie's start) writes the one naming the agent
			key := agentKeyAt(k.id, at.gw())
			if t["api_key"] == at.gwKey() {
				key = at.gwKey()
			}
			return wiringOff(k.name, path, func(k string) (string, bool) { v, ok := t[k]; return v, ok },
				"base_url", at.v1(), "api_key", key)
		},
		Fields: []Field{
			{
				Key: "model", Label: "model",
				Get: func() string { v, _ := get("default"); return v },
				Set: func(v string) error {
					ref, ours := strings.CutPrefix(v, magpieID+"/")
					if ours && refused(k.id, ref) {
						return unserved(k.name, ref)
					}
					return onceThen(path, func(file string, then func(func())) error {
						return setModel(file, then, v)
					})
				},
				Back: func(v string) error {
					return onceThen(path, func(file string, then func(func())) error {
						if err := setModel(file, then, ""); err != nil {
							return err
						}
						return setModel(file, then, v)
					})
				},
				Options: func(cur map[string]string) []Option {
					return k.options(dir, path, cur["model"])
				},
			},
			{
				// the effort new sessions start with; Grok applies it to a
				// model that supports it and ignores it otherwise
				Key: "effort", Label: "effort",
				Get: func() string { v, _ := get("default_reasoning_effort"); return v },
				Set: func(v string) error {
					if v == "" {
						return edit.DelTOMLKey(path, "models", "default_reasoning_effort")
					}
					// any other word stops the agent at start-up ("invalid
					// reasoning effort", kigi 0.1.22 on `magpie kigi effort
					// ultra`), so it is refused here instead
					if !slices.Contains(grokEfforts, v) {
						return fmt.Errorf("%s takes no effort %q: %s", k.name, v, strings.Join(grokEfforts, ", "))
					}
					return edit.SetTOMLKey(path, "models", "default_reasoning_effort", v)
				},
				Options: func(cur map[string]string) []Option {
					if es := efforts(cur["model"]); es != nil {
						return static(es...)
					}
					return static("low", "medium", "high")
				},
			},
		},
	}, path)
	a.through = func(prefix string) error {
		had, err := grokHadIn(path)
		if err != nil {
			return err
		}
		if len(had.urls) == 0 {
			return fmt.Errorf("connect %s to magpie first: pick one of magpie's models for it on the Agents page", k.name)
		}
		return edit.Once(path, func(file string) error {
			for _, id := range slices.Sorted(maps.Keys(had.urls)) {
				if err := edit.SetTOMLKey(file, "model."+strconv.Quote(magpieID+"/"+id), "base_url", prefix+at.v1()); err != nil {
					return err
				}
			}
			return nil
		})
	}
	return a
}

// GrokThrough points the base_url of Grok Build's magpie model tables (a,
// Grok Build) at the gateway through prefix, an address a local proxy takes
// the gateway's after (billion-context's http://127.0.0.1:8787/bili/), or
// back at the gateway with "". Grok Build must be on magpie already. A model
// pick and a sync keep the prefix (grokPrefix, #8369).
func GrokThrough(a *Agent, prefix string) error {
	if a == nil || a.ID != "grok" || a.through == nil {
		return fmt.Errorf("not Grok Build")
	}
	return a.through(prefix)
}

// GrokURL is the base_url of Grok Build's first magpie model table (a, Grok
// Build), "" without one.
func GrokURL(a *Agent) string {
	if a == nil {
		return ""
	}
	// read again only when the config changes: billion-context's keeper
	// asks every 30 s, and a parse of the whole config is ~0.8 MB
	u, err := filememo.Read("grok url", a.Path, grokURLOf)
	if err != nil {
		return ""
	}
	return u
}

// grokURLOf is the base_url of magpie's first model table, by catalog id,
// in a config's bytes.
func grokURLOf(b []byte) (string, error) {
	had, err := grokHadOf(b)
	if err != nil {
		return "", err
	}
	for _, id := range slices.Sorted(maps.Keys(had.urls)) {
		return had.urls[id], nil
	}
	return "", nil
}

// grokPrefix keeps a loopback proxy prefix across model picks and syncs,
// also when a billion-context lane still names the gateway's previous port.
func grokPrefix(at place, had grokHad) string {
	for _, id := range slices.Sorted(maps.Keys(had.urls)) {
		v := strings.TrimSuffix(strings.TrimSpace(had.urls[id]), "/")
		if p, ok := strings.CutSuffix(v, at.v1()); ok && p != "" && loopbackWithPath(strings.TrimSuffix(p, "/")) {
			return p
		}
		if p := biliToMagpie(v); p != "" {
			return p
		}
	}
	return ""
}

// grokOwnOptions are the models Grok Build offers its signed-in account: as
// it last listed them itself (models_cache.json in its home), and as magpie
// last listed them for a Grok subscription; then the models of the user's
// own config.toml tables, and the current one. Grok asks for them itself,
// on its sign-in or their own key, so each says so (Direct): a row not
// connected listed nothing of Grok's own, only magpie's, unless a Grok
// subscription was signed in in magpie (EZN7L2C3, #834).
// grokVia is magpie's rows for Grok Build, each marked Same where it is
// the account Grok Build is signed in to, kept as viaMagpieShared keeps
// its list: a copy marked again for every look was most of what the
// window's state spent on Grok Build. Read only.
func grokVia() []Option {
	return builtOptions.shared("grok\x00"+magpieID+"/\x00same", func() []Option {
		opts := buildVia("grok", magpieID+"/")
		for i := range opts {
			opts[i].Same = opts[i].own
		}
		return opts
	})
}

// grokCached is a model in Grok Build's models_cache.json that it shows.
type grokCached struct{ id, name string }

// grokCache is models_cache.json's shown models, read again only once the
// file changed: it is a few hundred KB, read and walked for every look.
func grokCache(path string) []grokCached {
	ms, _ := filememo.Read("grok models cache", path, func(raw []byte) ([]grokCached, error) {
		var out []grokCached
		gjson.GetBytes(raw, "models").ForEach(func(k, v gjson.Result) bool {
			if !v.Get("info.hidden").Bool() {
				out = append(out, grokCached{k.String(), v.Get("info.name").String()})
			}
			return true
		})
		return out, nil
	})
	return ms
}

func grokOwnOptions(dir, path, cur string) []Option {
	seen := map[string]bool{}
	var out []Option
	add := func(id, name, direct string) {
		if id == "" || seen[id] || strings.HasPrefix(id, magpieID+"/") {
			return
		}
		seen[id] = true
		o := Option{Value: id, Icon: "xai", Direct: direct}
		if name != "" && name != id {
			o.Label = name
		}
		out = append(out, o)
	}
	// dir and path empty: a stopped distro's, whose files aren't read (#3896)
	if dir != "" {
		for _, m := range grokCache(filepath.Join(dir, "models_cache.json")) {
			add(m.id, m.name, "xAI")
		}
	}
	ms, _, _ := catalog.Live("grok")
	for _, m := range ms {
		add(m.ID, "", "xAI")
	}
	// the user's own [model."<id>"] tables, each on its own endpoint
	if path != "" {
		_ = edit.EachTOMLTable(path, func(t edit.TOMLTable) {
			id, ok := strings.CutPrefix(t.Name(), "model.")
			if !ok {
				return
			}
			if u, err := strconv.Unquote(id); err == nil {
				id = u
			}
			direct := "xAI"
			if h := hostOf(t.Scalar("base_url")); h != "" {
				direct = h
			}
			add(id, t.Scalar("name"), direct)
		})
	}
	if cur != "" && !seen[cur] && !strings.HasPrefix(cur, magpieID+"/") {
		out = append([]Option{{Value: cur, Icon: modelIcon("", cur), Direct: "xAI"}}, out...)
	}
	return group("Grok Build CLI", out)
}

// what grok says after a change (notice.go)
var (
	noticeGrok = newNotice("Grok Build reads its settings at start-up — restart open grok sessions to use this.")
)
