package agent

import (
	"fmt"
	"path/filepath"
	"slices"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/provider"
	"gopkg.in/yaml.v3"
)

// The protocol DeepSeek Harness asks magpie's models on, picked in its row
// as OpenCode 2's is (L on Discord: Magpie在agent接入的地址能否加个选择协议，
// 选择chat，responses或者messages，DeepSeek harness等都是支持多协议的).
// dsh's llm-pi-ai takes one api per route (its profile schema's
// `api: openai-completions | openai-responses | anthropic-messages |
// google-generative-ai`, @deepseek-ai/dsh-llm-pi-ai 0.2.2-rc.5 and
// 0.2.3-alpha.4; a model has no api of its own), and magpie writes a route
// per protocol (dshKinds). Unpicked, each model goes on the route of the
// API its provider serves it on natively (dshRouteOf), as before. Picked,
// every model goes on the route of that API, and the gateway translates
// for a model served on another: magpie's other routes go, as a route left
// with no models does. With Provider before model names each provider's
// route is on the pick too. Gemini's API is not offered, as for Pi and
// OpenCode: a dsh before 0.2.2-rc.2 refuses its whole config over it.
//
// The pick is kept per dsh home (DS Bot's is its own) and is the newer
// word: a pick sets each of magpie's routes back on its own api, so one the
// user set in dsh's Models page before it gives way, and one they set
// there after it stays (dshAPI).

// dshProtocolKey is where the stash keeps the protocol picked for the dsh
// home dir.
func dshProtocolKey(dir string) string { return "dsh.protocol:" + filepath.Clean(dir) }

// dshHomeOf is the dsh home a path magpie reads there belongs to: the home
// itself, a file at its top (config.yaml, settings.yaml, the home patch) or
// a profile's patch list.
func dshHomeOf(path string) string {
	p := filepath.Clean(path)
	switch filepath.Base(p) {
	case "cordis.patch.yml", "config.yaml", "settings.yaml":
		p = filepath.Dir(p)
		if filepath.Base(filepath.Dir(p)) == "profiles" {
			p = filepath.Dir(filepath.Dir(p))
		}
	}
	return p
}

// dshProtocolPick is the protocol picked for the dsh home holding path, as
// the row has it: "" for each model's own.
func dshProtocolPick(path string) string {
	if path == "" {
		return ""
	}
	v := stashShared()[dshProtocolKey(dshHomeOf(path))]
	if !slices.Contains(openCodePicks, v) {
		return ""
	}
	return v
}

// dshPickAPIs is a model's APIs as the pick puts it on a route
// (dshRouteOf): none for Chat; ok false when nothing is picked.
func dshPickAPIs(pick string) (apis []string, ok bool) {
	switch pick {
	case openCodeChat:
		return nil, true
	case openCodeResponses:
		return []string{string(provider.Responses)}, true
	case openCodeMessages:
		return []string{string(provider.Anthropic)}, true
	}
	return nil, false
}

// dshOnPick puts every model (written in place) on the route of the
// protocol picked, and leaves them as they are with none picked.
func dshOnPick(models []catalog.Model, pick string) []catalog.Model {
	apis, ok := dshPickAPIs(pick)
	if !ok {
		return models
	}
	for i := range models {
		models[i].APIs = slices.Clone(apis)
	}
	return models
}

// dshProtocolField is dsh's protocol row: offered for a dsh of profiles
// (modern), the pick writing magpie's routes, to the gateway at gw, again
// (sync).
func dshProtocolField(at place, dir string, gw func() string, modern func() bool, sync func() error) Field {
	return Field{
		Key: "protocol", Label: "protocol", Quiet: true,
		Get: func() string { return dshProtocolPick(dir) },
		Set: func(v string) error {
			if !slices.Contains(openCodePicks, v) {
				return fmt.Errorf("protocol is %s, %s, %s or empty (each model's own), not %q", openCodeChat, openCodeResponses, openCodeMessages, v)
			}
			if v == dshProtocolPick(dir) {
				return nil
			}
			stash(map[string]string{dshProtocolKey(dir): v})
			if err := dshRoutesOnOwnAPI(at, dir, gw()); err != nil {
				return err
			}
			return sync()
		},
		Options: func(map[string]string) []Option {
			if at.cold || !modern() {
				return nil
			}
			return []Option{
				{Value: "", Label: "Each model's own", Note: "each model on the API its provider serves"},
				{Value: openCodeChat, Label: piProtocolNames[openCodeChat], Note: openCodeChat},
				{Value: openCodeResponses, Label: piProtocolNames[openCodeResponses], Note: openCodeResponses},
				{Value: openCodeMessages, Label: piProtocolNames[openCodeMessages], Note: openCodeMessages},
			}
		},
	}
}

// dshRoutesOnOwnAPI sets each of magpie's routes in the dsh home dir back
// on its own api (dshKinds), in the profiles' patch lists, the home patch
// and settings.yaml: an api set in dsh's Models page is kept by every sync
// (dshAPI), so a route set to Messages there would have held a pick of
// Responses off. Its address at the gateway, gw, is that API's, so a turn
// before the sync that follows is answered. Everything else on the route
// stays.
func dshRoutesOnOwnAPI(at place, dir, gw string) error {
	dshWrites.Lock()
	defer dshWrites.Unlock()
	for _, f := range append(dshProfiles(dir), dshHomePatch(dir)) {
		if _, _, err := dshRead(f); err != nil {
			continue
		}
		if err := dshChange(at, f, func(_ place, items []dshItem) ([]dshItem, bool, error) {
			i := dshConfigIndex(items, dshPiRow)
			if i < 0 {
				return nil, false, nil
			}
			n, err := dshNode(items[i])
			if err != nil || !dshOwnAPIs(yamlKey(yamlKey(n, "config"), "providers"), gw) {
				return nil, false, nil
			}
			lines, err := dshNodeLines(n)
			if err != nil {
				return nil, false, err
			}
			items[i] = dshItem{id: items[i].id, magpie: items[i].magpie, lines: lines}
			return items, true, nil
		}); err != nil {
			return err
		}
	}
	return edit.EditYAMLNode(dshSettings(dir), dshPiRow, func(n *yaml.Node) (bool, bool) {
		if n == nil || n.Kind != yaml.MappingNode {
			return false, false
		}
		return dshOwnAPIs(yamlKey(n, "providers"), gw), false
	})
}

// dshOwnAPIs sets the api of each of magpie's routes in providers that has
// another back to the route's own, with its address at the gateway gw, and
// says whether one changed.
func dshOwnAPIs(providers *yaml.Node, gw string) bool {
	changed := false
	for _, k := range dshRouteKeys(providers) {
		kind := dshKindOf(k)
		if kind == nil {
			continue
		}
		route := yamlKey(providers, k)
		if v := yamlKey(route, "api"); v != nil && v.Kind == yaml.ScalarNode && v.Value != kind.api {
			v.Value = kind.api
			v.Style = 0
			if base := yamlKey(route, "baseURL"); base != nil && base.Kind == yaml.ScalarNode {
				base.Value = dshBaseURL(kind.api, gw)
			}
			changed = true
		}
	}
	return changed
}
