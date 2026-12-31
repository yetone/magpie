package agent

// cc-haha (NanmiCoder/cc-haha) is a fork of Claude Code with a desktop app
// (Claude Code Haha) and a CLI (cc-haha, claude-haha). It reads Claude
// Code's own folder, CLAUDE_CONFIG_DIR else ~/.claude, and keeps its
// providers in cc-haha/providers.json there
// (src/server/services/providerService.ts): {schemaVersion, activeId,
// providers: [...], providerOrder, ...}. The provider whose id is activeId
// is the one every session uses: the CLI reads it from this file at each
// start (mergeActiveProviderManagedEnv), the desktop app as it starts or as
// its Settings › Providers is opened; null is Anthropic's own sign-in.
//
// cc-haha has a Magpie preset of its own (presetId "magpie",
// magpieGateway.ts): no key, as its preset sends ANTHROPIC_AUTH_TOKEN
// magpie-cc-haha (gateway.TokenFor), which names cc-haha in usage; the
// gateway's address and Anthropic's Messages format; models.main, haiku,
// sonnet and opus named as the gateway's /v1/models names them, a Claude
// model with a 1M window marked [1m]; each model's window and reply limit
// in modelContextWindows and modelMaxOutputTokens. magpie writes the same
// entry, so cc-haha's own sync (syncMagpieProviders, which brings every
// Magpie entry's address and limits up to the gateway's catalog whenever
// it reads it) and magpie's agree. An entry of that preset the user made
// in cc-haha is used rather than a second one.
//
// Connecting makes that entry active. What was active, and the entry as it
// was, are stashed and put back on Disconnect; an entry magpie added goes
// again, and so does a file magpie made, once nothing else is in it. The
// desktop app copies the active provider's env into cc-haha/settings.json
// under providerEnvOwner; where that is magpie's entry on Disconnect, the
// copied keys go too (clearProviderFromSettings), or a CLI with no provider
// active would still reach the gateway.

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/jsonread"
)

const (
	ccHahaID = "cc-haha"
	// ccHahaPreset is cc-haha's own preset for magpie (providerPresets.json)
	ccHahaPreset = "magpie"
	// ccHahaSchema is the providers.json schema cc-haha 0.9 writes
	// (CURRENT_PROVIDER_INDEX_SCHEMA_VERSION)
	ccHahaSchema = 11
)

// ccHahaBuiltIn are the providers cc-haha lists after the user's own in
// providerOrder (BUILT_IN_PROVIDER_IDS).
var ccHahaBuiltIn = []string{"claude-official", "openai-official", "grok-official", "deepseek-account"}

// ccHahaManagedEnv are the keys of cc-haha/settings.json's env the desktop
// app writes for the active provider (MANAGED_PROVIDER_ENV_KEYS and the
// Magpie preset's defaultEnv), which it takes out again when no provider is
// active.
var ccHahaManagedEnv = []string{
	"ANTHROPIC_BASE_URL", "ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN",
	"ENABLE_TOOL_SEARCH", "CLAUDE_CODE_DISABLE_EXPERIMENTAL_BETAS", "ANTHROPIC_MODEL",
	"ANTHROPIC_DEFAULT_FABLE_MODEL", "ANTHROPIC_DEFAULT_FABLE_MODEL_DESCRIPTION",
	"ANTHROPIC_DEFAULT_FABLE_MODEL_NAME", "ANTHROPIC_DEFAULT_FABLE_MODEL_SUPPORTED_CAPABILITIES",
	"ANTHROPIC_DEFAULT_HAIKU_MODEL", "ANTHROPIC_DEFAULT_HAIKU_MODEL_SUPPORTED_CAPABILITIES",
	"ANTHROPIC_DEFAULT_SONNET_MODEL", "ANTHROPIC_DEFAULT_SONNET_MODEL_SUPPORTED_CAPABILITIES",
	"ANTHROPIC_DEFAULT_OPUS_MODEL", "ANTHROPIC_DEFAULT_OPUS_MODEL_SUPPORTED_CAPABILITIES",
	"CLAUDE_CODE_AUTO_COMPACT_WINDOW", "CLAUDE_CODE_ATTRIBUTION_HEADER",
	"CLAUDE_CODE_MODEL_CONTEXT_WINDOWS", "CLAUDE_CODE_MODEL_MAX_OUTPUT_TOKENS",
	"CLAUDE_CODE_PROVIDER_MAX_OUTPUT_TOKENS",
}

// ccHahaApp are the desktop app's processes, for pgrep -f: the Mac's
// bundle, Windows' executable and the deb's.
var ccHahaApp = []string{`Claude Code Haha\.app/`, `Claude Code Haha\.exe`, `(^|/)claude-code-desktop( |$)`}

// ccHahaTiers are the models of an entry: main, then the tiers Claude Code
// picks among (fable may be missing).
var ccHahaTiers = []string{"haiku", "sonnet", "opus", "fable"}

func ccHaha(home string) *Agent {
	at := here(home)
	claudeDir := at.claudeDir()
	dir := filepath.Join(claudeDir, "cc-haha")
	path := filepath.Join(dir, "providers.json")
	settings := filepath.Join(dir, "settings.json")
	// legacy is where cc-haha before its own folder kept providers; it moves
	// it into the folder only while providers.json isn't there
	// (migrateLegacyRootProviders), so a file magpie made would lose it
	legacy := filepath.Join(claudeDir, "providers.json")
	key := func(k string) string { return "cc-haha:" + path + ":" + k }
	// keyActive is activeId as it was ("-": none), keyEntry the user's own
	// Magpie entry as it was, keyMade the id of one magpie added, keyNew a
	// file magpie made
	keyActive, keyEntry, keyMade, keyNew := key("active"), key("entry"), key("made"), key("new")
	index := func() (gjson.Result, bool) {
		raw, err := edit.Read(path)
		if err != nil || !jsonread.ValidBytes(raw) {
			return gjson.Result{}, false
		}
		r := gjson.ParseBytes(raw)
		return r, r.IsObject()
	}
	// active is the provider in use and its place in providers, -1 for none
	active := func(idx gjson.Result) (int, gjson.Result) {
		id := idx.Get("activeId")
		if id.Type != gjson.String {
			return -1, gjson.Result{}
		}
		i := -1
		for j, p := range idx.Get("providers").Array() {
			if p.Get("id").String() == id.String() {
				i = j
				break
			}
		}
		if i < 0 {
			return -1, gjson.Result{}
		}
		return i, idx.Get("providers").Array()[i]
	}
	model := func() string {
		idx, ok := index()
		if !ok {
			return ""
		}
		_, p := active(idx)
		return strings.TrimSuffix(p.Get("models.main").String(), "[1m]")
	}
	// ours: cc-haha runs a model of magpie's through a Magpie entry
	ours := func() bool {
		idx, ok := index()
		if !ok {
			return false
		}
		i, p := active(idx)
		return i >= 0 && p.Get("presetId").String() == ccHahaPreset && isMagpie(strings.TrimSuffix(p.Get("models.main").String(), "[1m]"))
	}
	connect := func(ref string) error {
		raw, err := edit.Read(path)
		if err != nil {
			return err
		}
		made := len(raw) == 0
		if made && isFile(legacy) {
			return errors.New("cc-haha hasn't moved its providers into " + dir + " yet: open cc-haha once, then pick the model again")
		}
		if !made && !jsonread.ValidBytes(raw) {
			return errors.New(path + " isn't JSON magpie can read: it's left as it is")
		}
		idx := gjson.ParseBytes(raw)
		if !made && !idx.Get("providers").IsArray() {
			return errors.New(path + " has no list of providers magpie can read: it's left as it is")
		}
		providers := idx.Get("providers").Array()
		ai, _ := active(idx)
		// the Magpie entry to use: the active one, else the first
		at := -1
		if ai >= 0 && providers[ai].Get("presetId").String() == ccHahaPreset {
			at = ai
		} else {
			for j, p := range providers {
				if p.Get("presetId").String() == ccHahaPreset && p.Get("id").Type == gjson.String {
					at = j
					break
				}
			}
		}
		if !ours() {
			forget(keyActive, keyEntry, keyMade, keyNew)
			was := "-"
			if a := idx.Get("activeId"); a.Exists() {
				was = a.Raw
			}
			stash(map[string]string{keyActive: was})
			if at >= 0 {
				stash(map[string]string{keyEntry: providers[at].Raw})
			}
			if made {
				stash(map[string]string{keyNew: "1"})
			}
		}
		var entry map[string]json.RawMessage
		var id string
		if at >= 0 {
			if err := json.Unmarshal([]byte(providers[at].Raw), &entry); err != nil {
				return err
			}
			id = providers[at].Get("id").String()
		} else {
			id = ccHahaNewID(providers)
			entry = map[string]json.RawMessage{}
			putJSON(entry, "id", id)
			putJSON(entry, "presetId", ccHahaPreset)
			putJSON(entry, "name", "Magpie")
			stash(map[string]string{keyMade: id})
		}
		ccHahaFill(entry, ref, gjson.Get(providers0(providers, at), "models"))
		b, err := json.Marshal(entry)
		if err != nil {
			return err
		}
		elems := make([]json.RawMessage, 0, len(providers)+1)
		for _, p := range providers {
			elems = append(elems, json.RawMessage(p.Raw))
		}
		if at >= 0 {
			elems[at] = b
		} else {
			elems = append(elems, b)
		}
		order := ccHahaOrder(idx, providers, id)
		if made {
			if err := os.MkdirAll(dir, 0o700); err != nil {
				return err
			}
			// cc-haha writes it 0600, as it may hold keys
			f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
			if err != nil {
				return err
			}
			f.Close()
			raw = []byte("{\n  \"schemaVersion\": 11,\n  \"activeId\": null,\n  \"providers\": [],\n  \"providerOrder\": [],\n  \"officialProviderModels\": {},\n  \"officialProviderContextWindows\": {}\n}\n")
		}
		out, err := edit.PatchJSON(raw, []edit.KV{
			{Path: "providers", Value: elems},
			{Path: "activeId", Value: id},
			{Path: "providerOrder", Value: order},
		}, nil)
		if err != nil {
			return err
		}
		return edit.WriteAtomic(path, out)
	}
	disconnect := func() error {
		idx, ok := index()
		if !ok {
			return nil
		}
		raw, err := edit.Read(path)
		if err != nil {
			return err
		}
		_, cur := active(idx)
		curID := cur.Get("id").String()
		madeFile := unstash(keyNew) != ""
		madeID := unstash(keyMade)
		wasEntry := unstash(keyEntry)
		wasActive := unstash(keyActive)
		providers := idx.Get("providers").Array()
		elems := make([]json.RawMessage, 0, len(providers))
		var order []string
		for _, o := range idx.Get("providerOrder").Array() {
			order = append(order, o.String())
		}
		for _, p := range providers {
			pid := p.Get("id").String()
			switch {
			case madeID != "" && pid == madeID:
				order = slices.DeleteFunc(order, func(o string) bool { return o == pid })
				continue
			case wasEntry != "" && pid == gjson.Get(wasEntry, "id").String():
				elems = append(elems, json.RawMessage(wasEntry))
			default:
				elems = append(elems, json.RawMessage(p.Raw))
			}
		}
		set := []edit.KV{{Path: "providers", Value: elems}}
		var del []string
		if idx.Get("providerOrder").IsArray() {
			set = append(set, edit.KV{Path: "providerOrder", Value: order})
		}
		switch {
		case wasActive == "-":
			del = append(del, "activeId")
		case wasActive != "" && jsonread.Valid(wasActive) && (gjson.Parse(wasActive).Type != gjson.String || slices.ContainsFunc(elems, func(e json.RawMessage) bool {
			return gjson.GetBytes(e, "id").String() == gjson.Parse(wasActive).String()
		})):
			set = append(set, edit.KV{Path: "activeId", Value: json.RawMessage(wasActive)})
		default:
			// no provider of the user's to go back to: Anthropic's own
			set = append(set, edit.KV{Path: "activeId", Value: nil})
		}
		out, err := edit.PatchJSON(raw, set, del)
		if err != nil {
			return err
		}
		// one write, or none where the file goes: emptied and then removed,
		// it changes twice under a cc-haha that watches it
		if err := edit.Once(path, func(file string) error {
			if err := edit.WriteAtomic(file, out); err != nil {
				return err
			}
			if madeFile && ccHahaEmpty(file) {
				return edit.Remove(file)
			}
			return nil
		}); err != nil {
			return err
		}
		return ccHahaSettingsOff(settings, curID)
	}
	return atomic(&Agent{
		ID: ccHahaID, Name: "cc-haha", Icon: "cc-haha",
		Bin: "cc-haha", Dir: dir, Path: path,
		sign:     func() bool { return at.spell == nil && (&Agent{ID: ccHahaID}).HasApp() },
		ListOnly: true,
		Notice: func() string {
			if Running(ccHahaApp...) {
				return noticeCcHaha.String()
			}
			return ""
		},
		Sync: func() error {
			if !ours() {
				return nil
			}
			idx, _ := index()
			i, p := active(idx)
			entry := map[string]json.RawMessage{}
			if err := json.Unmarshal([]byte(p.Raw), &entry); err != nil {
				return err
			}
			main := strings.TrimSuffix(p.Get("models.main").String(), "[1m]")
			ccHahaFill(entry, main, p.Get("models"))
			want, err := json.Marshal(entry)
			if err != nil {
				return err
			}
			if sameJSON(p.Raw, json.RawMessage(want)) {
				return nil
			}
			return edit.SetJSON(path, edit.KV{Path: "providers." + strconv.Itoa(i), Value: json.RawMessage(want)})
		},
		Check: func() string {
			if !ours() {
				return ""
			}
			return wiringOff("cc-haha", path, func(k string) (string, bool) {
				idx, _ := index()
				_, p := active(idx)
				r := p.Get(k)
				return r.String(), r.Exists()
			}, "baseUrl", gateway.URL())
		},
		Fields: []Field{{
			Key: "model", Label: "model",
			Get: model,
			Set: func(v string) error {
				if isMagpie(v) {
					return connect(v)
				}
				if ours() {
					return disconnect()
				}
				return nil
			},
			Options: func(cur map[string]string) []Option {
				var own []Option
				if c := cur["model"]; c != "" && !isMagpie(c) {
					own = append(own, Option{Value: c, Icon: modelIcon("", c)})
				}
				return withVia(group("cc-haha", own), ccHahaID, "")
			},
		}},
	}, path, settings)
}

// providers0 is the raw entry at i, "" for none.
func providers0(ps []gjson.Result, i int) string {
	if i < 0 {
		return ""
	}
	return ps[i].Raw
}

func putJSON(m map[string]json.RawMessage, k string, v any) {
	b, _ := json.Marshal(v)
	m[k] = b
}

// ccHahaNewID is an id for magpie's entry no provider has: magpie, else
// magpie-2 and on.
func ccHahaNewID(ps []gjson.Result) string {
	taken := func(id string) bool {
		return slices.Contains(ccHahaBuiltIn, id) || slices.ContainsFunc(ps, func(p gjson.Result) bool { return p.Get("id").String() == id })
	}
	id := magpieID
	for n := 2; taken(id); n++ {
		id = magpieID + "-" + strconv.Itoa(n)
	}
	return id
}

// ccHahaOrder is providerOrder with id among the user's providers, before
// cc-haha's built-in ones (normalizeProviderOrder adds a missing id after
// them).
func ccHahaOrder(idx gjson.Result, ps []gjson.Result, id string) []string {
	var order []string
	if o := idx.Get("providerOrder"); o.IsArray() {
		for _, e := range o.Array() {
			order = append(order, e.String())
		}
	} else {
		for _, p := range ps {
			order = append(order, p.Get("id").String())
		}
		order = append(order, ccHahaBuiltIn...)
	}
	if slices.Contains(order, id) {
		return order
	}
	at := slices.IndexFunc(order, func(o string) bool { return slices.Contains(ccHahaBuiltIn, o) })
	if at < 0 {
		return append(order, id)
	}
	return slices.Insert(order, at, id)
}

// ccHahaFill makes entry magpie's for main, a model of magpie's as the
// gateway names it: the gateway's address, Anthropic's format, main for
// each tier where the tier was on the model before (was, the entry's
// models) or on none of magpie's, and the limits of magpie's models. What
// else the entry holds stays.
func ccHahaFill(entry map[string]json.RawMessage, main string, was gjson.Result) {
	putJSON(entry, "baseUrl", gateway.URL())
	// no key, as cc-haha's own preset writes it: the preset sends
	// TokenFor(cc-haha); one that reaches the gateway elsewhere (a pinned
	// MAGPIE_ADDR) is given the key it needs
	k := ""
	if ak := agentKey(ccHahaID); ak != gateway.TokenFor(ccHahaID) {
		k = ak
	}
	putJSON(entry, "apiKey", k)
	putJSON(entry, "apiFormat", "anthropic")
	putJSON(entry, "runtimeKind", "anthropic_compatible")
	if _, ok := entry["toolSearchEnabled"]; !ok {
		putJSON(entry, "toolSearchEnabled", false)
	}
	windows, outputs := map[string]int{}, map[string]int{}
	ctx := 0
	for _, m := range sharedModels(ccHahaID) {
		if m.ID == main {
			ctx = m.Context
		}
		// the ranges cc-haha keeps (modelContextWindows.ts)
		if m.Context >= 16000 && m.Context <= 10_000_000 {
			windows[m.ID] = m.Context
		}
		if o := maxTokens(m); m.Output > 0 && o >= 1024 && o <= 10_000_000 {
			outputs[m.ID] = o
		}
	}
	run := ccHahaRuntime(main, ctx)
	old := strings.TrimSuffix(was.Get("main").String(), "[1m]")
	models := map[string]string{"main": run}
	for _, tier := range ccHahaTiers {
		cur := was.Get(tier).String()
		bare := strings.TrimSuffix(cur, "[1m]")
		switch {
		case cur != "" && bare != old && isMagpie(bare):
			models[tier] = cur // a model of magpie's the user picked for it
		case tier == "fable" && cur == "":
		default:
			models[tier] = run
		}
	}
	putJSON(entry, "models", models)
	delete(entry, "modelContextWindows")
	delete(entry, "modelMaxOutputTokens")
	if len(windows) > 0 {
		putJSON(entry, "modelContextWindows", windows)
	}
	if len(outputs) > 0 {
		putJSON(entry, "modelMaxOutputTokens", outputs)
	}
}

// ccHahaRuntime is a model as cc-haha's Magpie entry names it
// (magpieRuntimeModelId): a Claude model with a window of 1M or more
// marked [1m], for the 1M beta header Claude Code sends only then.
func ccHahaRuntime(id string, ctx int) string {
	if strings.Contains(strings.ToLower(id), "claude") && ctx >= 1_000_000 {
		return id + "[1m]"
	}
	return id
}

// ccHahaSettingsOff takes the env the desktop app copied from provider id
// out of cc-haha/settings.json, as cc-haha does when no provider is active
// (clearProviderFromSettings): only where providerEnvOwner says it is that
// provider's.
func ccHahaSettingsOff(path, id string) error {
	if id == "" {
		return nil
	}
	if owner, _ := edit.GetJSON(path, "providerEnvOwner"); owner != id {
		return nil
	}
	del := []string{"providerEnvOwner"}
	env := gjson.Parse(func() string { s, _ := edit.GetJSONRaw(path, "env"); return s }())
	left := 0
	env.ForEach(func(k, _ gjson.Result) bool {
		if slices.Contains(ccHahaManagedEnv, k.String()) {
			del = append(del, "env."+gjson.Escape(k.String()))
		} else {
			left++
		}
		return true
	})
	if env.IsObject() && left == 0 {
		del = []string{"providerEnvOwner", "env"}
	}
	return edit.DelJSON(path, del...)
}

// ccHahaEmpty says providers.json holds nothing but what cc-haha writes in
// a new one: no provider, none active, and empty lists.
func ccHahaEmpty(path string) bool {
	raw, err := edit.Read(path)
	if err != nil || !jsonread.ValidBytes(raw) {
		return false
	}
	empty := true
	gjson.ParseBytes(raw).ForEach(func(k, v gjson.Result) bool {
		switch k.String() {
		case "schemaVersion":
		case "activeId":
			empty = v.Type == gjson.Null
		case "providers":
			empty = v.IsArray() && len(v.Array()) == 0
		case "providerOrder":
			empty = !slices.ContainsFunc(v.Array(), func(o gjson.Result) bool { return !slices.Contains(ccHahaBuiltIn, o.String()) })
		case "officialProviderModels", "officialProviderContextWindows":
			empty = len(v.Map()) == 0
		default:
			empty = false
		}
		return empty
	})
	return empty
}

// what cc-haha says after a change (notice.go)
var (
	noticeCcHaha = newNotice("Claude Code Haha reads its provider as a session starts — start a new session there to use this.")
)
