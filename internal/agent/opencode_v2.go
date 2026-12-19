package agent

import (
	"encoding/json"
	"errors"
	"maps"
	"strings"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/provider"
)

// OpenCode 2 reads OpenCode 1's config and turns it into its own words as
// it loads it (packages/core/src/config/normalize.ts at v2.2.6): provider
// into providers, small_model into agents.title.model. A model's reasoning,
// which OpenCode 2 doesn't read, it drops with a WARN on every load, one per
// model ("omitted unsupported legacy setting", kaising00 on X). Where the
// OpenCode the config is for is 2.x, magpie writes the file in OpenCode 2's
// words: magpie's provider under providers only (openCodeNative), its small
// model under agents.title.model. For OpenCode 1, or a version not known,
// it writes OpenCode 1's, which every OpenCode reads.

// openCodeVersion is openCodeVersionHere; a var so tests can fake it.
var openCodeVersion = heldOpenCodeVersion

// heldOpenCodeVersion is openCodeVersionHere, looked up once while a
// request holds the catalog (provider.Held). Each OpenCode-like agent's
// fields ask it as the window lists them (the protocol picker, where the
// config goes), and each ask ran opencode on PATH's version look, then
// stat'ed every app folder's bundles and read opencode-cli.version in
// each: 8% of a Providers page's CPU.
func heldOpenCodeVersion() string {
	return provider.Held("opencode version", openCodeVersionHere)
}

// openCodeVersionHere is the version of the opencode on PATH, else of the
// one an OpenCode desktop app runs (OpenCodeDesktopCLIVersion), "" when
// not known.
func openCodeVersionHere() string {
	if v := (&Agent{ID: "opencode", Bin: "opencode"}).InstalledVersion(); v != "" {
		return v
	}
	return OpenCodeDesktopCLIVersion()
}

// OpenCodeChannelBuild says whether OpenCode version v is a build off one
// of OpenCode 2's channels. @opencode/cli's dev and beta are published as
// 0.0.0-dev-1431 and 0.0.0-beta-19507, numbered by build, and OpenCode
// (Rune) bundles the dev one (anomalyco/opencode-rune's
// scripts/fetch-cli.mjs puts @opencode/cli-<target>@dev and its
// opencode-cli.version in the app), so its CLI says 0.0.0-dev-<n> (L on
// Discord: magpie took Rune's for an OpenCode 1, wrote its config back on
// Chat Completions over the user's Responses and offered no protocol).
// Each is cut from OpenCode 2's main. OpenCode 1's opencode-ai numbers its
// own by the minute (0.0.0-dev-202611170722,
// 0.0.0-snapshot-proxy-202512080622) or the millisecond
// (0.0.0-1748650942428), which this leaves out, as it does a bare 0.0.0
// and npm's placeholder 0.0.0-reserved.
func OpenCodeChannelBuild(v string) bool {
	rest, ok := strings.CutPrefix(strings.TrimPrefix(strings.TrimSpace(v), "v"), "0.0.0-")
	if !ok {
		return false
	}
	i := strings.LastIndexByte(rest, '-')
	if i <= 0 {
		return false
	}
	channel, n := rest[:i], rest[i+1:]
	// a build number, never a time
	if n == "" || len(n) > 9 || strings.Trim(n, "0123456789") != "" {
		return false
	}
	return strings.Trim(strings.ToLower(channel), "abcdefghijklmnopqrstuvwxyz0123456789-") == ""
}

// openCodeTwo is whether the OpenCode at a place is 2.x: the one on this
// machine's PATH, or the distro's, as its probe found it.
func openCodeTwo(at place) bool {
	n, ok := openCodeVersionParts(openCodeVersionAt(at))
	return ok && n[0] >= 2
}

// openCodeTitleKey is where OpenCode 2 keeps the model it titles sessions
// with, which OpenCode 1's small_model became.
const openCodeTitleKey = "agents.title.model"

// ocFile is an OpenCode config magpie writes its provider into: two when
// the OpenCode reading it is 2.x, block magpie's provider in OpenCode 1's
// words (magpieProviderJSONAt).
type ocFile struct {
	path     string
	two      bool
	discover bool // the OpenCode loads magpie's plugin (opencode_discover.go)
	block    func() any
	// OpenChamber's OpenCode reads it too (openCodeListOf), and chamber
	// is magpie's block with OpenChamber's models where they aren't
	// block's, else nil
	shared  bool
	chamber func() any
	// the protocol the client set for magpie's provider stays
	// (opencode_follow.go): on and chamberOn are block and chamber on an
	// api (nil: as they are), fixed that one is picked in OpenCode's row,
	// which the file is written on instead, picks the client's, by key,
	// read as a sync starts, and bare that the plugin lists the models
	on, chamberOn func(api string) any
	fixed         bool
	picks         map[string]ocPick
	bare          bool
}

// sync brings magpie's provider in the file up to date, and writes it
// where it is missing when put (a model of magpie's is chosen there). For
// OpenCode 2 a provider of magpie's under provider, and a small_model of
// magpie's, move to OpenCode 2's words first.
//
// Where the OpenCode finds magpie's models itself (discover), the file has
// magpie's provider without them, and magpie's plugin beside it.
func (f ocFile) sync(put bool) error {
	f.picks = f.clientPicks()
	var err error
	if f.discover {
		err = f.syncFound(put)
	} else {
		err = f.syncListed(put)
		if unstashPeek(openCodeDiscoverKey(f.path)) != "" {
			stash(map[string]string{openCodeDiscoverKey(f.path): ""})
		}
	}
	if err = errors.Join(err, f.pluginSynced()); err == nil {
		f.recordWanted()
	}
	return err
}

// syncFound is sync for an OpenCode that finds magpie's models itself:
// magpie's models in the file go first, leaving what the user said of
// them (modelsLeft), and the provider is written without them.
func (f ocFile) syncFound(put bool) error {
	moved := unstashPeek(openCodeDiscoverKey(f.path)) != ""
	listed := f
	listed.bare = true
	v1, native := f.blockAt(openCodeV1Key), f.blockAt(openCodeNativeKey)
	var err error
	if !f.two {
		err = f.modelsLeft(openCodeV1Key, openCodeKept(f.path, v1)(), v1(), moved)
		if edit.HasJSON(f.path, openCodeNativeKey) && err == nil {
			err = f.modelsLeft(openCodeNativeKey, openCodeNativeKept(f.path, native)(), openCodeNative(native()), moved)
		}
	} else {
		if err := f.moveProvider(); err != nil {
			return err
		}
		if err := f.moveSmall(); err != nil {
			return err
		}
		err = f.modelsLeft(openCodeNativeKey, openCodeNativeKept(f.path, f.outputsKept)(), openCodeNative(native()), moved)
	}
	if err != nil {
		return err
	}
	if !moved {
		stash(map[string]string{openCodeDiscoverKey(f.path): "1"})
	}
	return listed.syncListed(put)
}

// syncListed is sync with magpie's models as block has them.
func (f ocFile) syncListed(put bool) error {
	if !f.two {
		v1 := openCodeKept(f.path, f.blockAt(openCodeV1Key))
		var err error
		if !edit.HasJSON(f.path, "provider."+magpieID) && put {
			err = edit.SetJSON(f.path, edit.KV{Path: "provider." + magpieID, Value: v1()})
		} else {
			err = syncJSONInOrder(f.path, "provider."+magpieID, v1)
		}
		// and where the file keeps it under providers too, which OpenCode
		// 2 reads instead, there as well (#3883)
		return errors.Join(err, syncOpenCodeNative(f.path, f.blockAt(openCodeNativeKey)))
	}
	if err := f.moveProvider(); err != nil {
		return err
	}
	if err := f.moveSmall(); err != nil {
		return err
	}
	native := openCodeNativeKept(f.path, f.outputsKept)
	if !edit.HasJSON(f.path, openCodeNativeKey) && put {
		return edit.SetJSON(f.path, edit.KV{Path: openCodeNativeKey, Value: native()})
	}
	return syncJSONInOrder(f.path, openCodeNativeKey, native)
}

// outputsKept is the block under providers with a limit.output the user
// typed into one of magpie's models kept (openCodeOutputsKept).
func (f ocFile) outputsKept() any {
	v := f.blockAt(openCodeNativeKey)()
	if b, ok := v.(map[string]any); ok {
		if ms, ok := b["models"].(orderedJSON); ok {
			openCodeOutputsKept(f.path, ms)
		}
	}
	return v
}

// moveProvider moves magpie's provider under provider to providers, in
// OpenCode 2's words, as OpenCode 2 itself reads it (openCodeFromV1): what
// the user added to it goes along. Where providers has magpie's already,
// OpenCode 2 reads that one whole and not the other (mergeMaps), so the
// other goes.
func (f ocFile) moveProvider() error {
	raw, ok := edit.GetJSONRaw(f.path, "provider."+magpieID)
	if !ok {
		return nil
	}
	if !edit.HasJSON(f.path, openCodeNativeKey) {
		v, ok := openCodeFromV1([]byte(raw))
		if !ok {
			// not a provider OpenCode reads: left as it is
			return nil
		}
		if err := edit.SetJSON(f.path, edit.KV{Path: openCodeNativeKey, Value: v}); err != nil {
			return err
		}
	}
	if err := edit.DelJSON(f.path, "provider."+magpieID); err != nil {
		return err
	}
	// and a provider left with nothing in it
	return f.dropEmpty("provider")
}

// moveSmall moves a small_model of magpie's to agents.title.model, where
// OpenCode 2 reads it, unless the title agent has a model of its own
// already, which OpenCode 2 reads instead.
func (f ocFile) moveSmall() error {
	sm, ok := edit.GetJSON(f.path, "small_model")
	if !ok || !usesMagpie(sm) {
		return nil
	}
	if edit.HasJSON(f.path, openCodeTitleKey) {
		return nil
	}
	if err := edit.SetJSON(f.path, edit.KV{Path: openCodeTitleKey, Value: sm}); err != nil {
		return err
	}
	return edit.DelJSON(f.path, "small_model")
}

// small is the file's small model as the OpenCode reading it takes it:
// for OpenCode 2 its title agent's, else small_model.
func (f ocFile) small() string {
	if f.two {
		if v, ok := edit.GetJSONRaw(f.path, openCodeTitleKey); ok {
			return openCodeSelection(v)
		}
	}
	v, _ := edit.GetJSON(f.path, "small_model")
	return v
}

// setSmall sets the file's small model: for OpenCode 2 its title agent's,
// with a small_model, which it would read only without one, gone.
func (f ocFile) setSmall(v string) error {
	if !f.two {
		if v == "" {
			return edit.DelJSON(f.path, "small_model")
		}
		return edit.SetJSON(f.path, edit.KV{Path: "small_model", Value: v})
	}
	if v == "" {
		if err := edit.DelJSON(f.path, "small_model", openCodeTitleKey); err != nil {
			return err
		}
		return f.dropEmpty("agents.title", "agents")
	}
	if err := edit.SetJSON(f.path, edit.KV{Path: openCodeTitleKey, Value: v}); err != nil {
		return err
	}
	return edit.DelJSON(f.path, "small_model")
}

// dropEmpty takes out each of keys, in order, that is an empty object.
func (f ocFile) dropEmpty(keys ...string) error {
	for _, k := range keys {
		if raw, ok := edit.GetJSONRaw(f.path, k); ok {
			var m map[string]json.RawMessage
			if json.Unmarshal([]byte(raw), &m) == nil && m != nil && len(m) == 0 {
				if err := edit.DelJSON(f.path, k); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// openCodeSelection is a model as OpenCode 2 has one, raw: "provider/model"
// (#variant), or {providerID, model, variant}, as "provider/model".
func openCodeSelection(raw string) string {
	var s string
	if json.Unmarshal([]byte(raw), &s) == nil {
		return s
	}
	var o struct {
		ProviderID string `json:"providerID"`
		Model      string `json:"model"`
	}
	if json.Unmarshal([]byte(raw), &o) != nil || o.ProviderID == "" || o.Model == "" {
		return ""
	}
	return o.ProviderID + "/" + o.Model
}

// openCodeFromV1 is a provider in OpenCode 1's words, raw, in OpenCode 2's,
// as OpenCode 2.2.6 reads it (packages/core/src/v1/config/migrate.ts,
// migrateStandardProvider): npm is package "aisdk:<npm>", api a baseURL in
// settings, options settings but for headers and body, which are the
// provider's own, and setCacheKey, which is compatibility's
// supportsPromptCacheKey. Of a model it keeps the parts magpie's models
// leave to the user, as openCodeNativeKept reads them: its name, limit and
// variants (openCodeNativeVariant); magpie writes the rest of its models
// whole. What OpenCode 2 doesn't read of OpenCode 1's (id, whitelist,
// blacklist) goes, as it goes there.
func openCodeFromV1(raw []byte) (orderedJSON, bool) {
	var p struct {
		API     string                     `json:"api"`
		Name    json.RawMessage            `json:"name"`
		Env     json.RawMessage            `json:"env"`
		NPM     string                     `json:"npm"`
		Options map[string]json.RawMessage `json:"options"`
		Models  json.RawMessage            `json:"models"`
	}
	if json.Unmarshal(raw, &p) != nil {
		return nil, false
	}
	out := orderedJSON{}
	if p.Name != nil {
		out = append(out, jsonPair{"name", p.Name})
	}
	if p.Env != nil {
		out = append(out, jsonPair{"env", p.Env})
	}
	if p.NPM != "" {
		out = append(out, jsonPair{"package", "aisdk:" + p.NPM})
	}
	if ck, ok := p.Options["setCacheKey"]; ok {
		out = append(out, jsonPair{"compatibility", map[string]any{"supportsPromptCacheKey": ck}})
	}
	if p.Options != nil || p.API != "" {
		settings := maps.Clone(p.Options)
		if settings == nil {
			settings = map[string]json.RawMessage{}
		}
		for _, k := range []string{"setCacheKey", "headers", "body"} {
			delete(settings, k)
		}
		if p.API != "" {
			b, _ := json.Marshal(p.API)
			settings["baseURL"] = b
		}
		out = append(out, jsonPair{"settings", settings})
	}
	for _, k := range []string{"headers", "body"} {
		if v, ok := p.Options[k]; ok {
			out = append(out, jsonPair{k, v})
		}
	}
	if p.Models != nil {
		ms := orderedJSON{}
		for _, mp := range objectPairs(p.Models) {
			var m struct {
				Name     json.RawMessage `json:"name"`
				Limit    json.RawMessage `json:"limit"`
				Variants json.RawMessage `json:"variants"`
			}
			if json.Unmarshal(mp.v.(json.RawMessage), &m) != nil {
				continue
			}
			e := orderedJSON{}
			if m.Name != nil {
				e = append(e, jsonPair{"name", m.Name})
			}
			if m.Limit != nil {
				e = append(e, jsonPair{"limit", m.Limit})
			}
			if m.Variants != nil {
				list := []any{}
				for _, vp := range objectPairs(m.Variants) {
					var opts map[string]any
					if json.Unmarshal(vp.v.(json.RawMessage), &opts) != nil {
						continue
					}
					list = append(list, openCodeNativeVariant(vp.k, opts))
				}
				e = append(e, jsonPair{"variants", list})
			}
			ms = append(ms, jsonPair{mp.k, e})
		}
		out = append(out, jsonPair{"models", ms})
	}
	return out, true
}
