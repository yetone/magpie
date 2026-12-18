package agent

import (
	"encoding/json"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/lastgood"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/steady"
	"gopkg.in/yaml.v3"
)

// A model of magpie's stays on the dsh route it was first written to
// (Goodwu on Discord: 自定义模型组还会在3个provider之间变化，这让dsh的
// subagent会找不到模型). magpie writes dsh a route per protocol (dshKinds),
// and the route a model went on was worked out again each round from what
// magpie knew then: a routing group's from the members found that minute
// (provider.GroupFinder: a member whose provider is off or out of keys,
// one its vendor's list dropped, a Manual pick changed) and their APIs
// (dshGroupAPIs, provider.GroupAPI), a lone model's from its vendor's
// live list (Provider.Native), and with Provider before model names a
// whole heading's from the most of its models (dshHeadingAPIs). A group
// went from magpie to magpie-anthropic and back. dsh names a model by
// route and id: its subagents' allowed models, the policy each session
// keeps, and the start, so the move left them naming a model no longer
// there.
//
// So the route each model (or, headed by provider, each heading) goes on
// is kept per dsh home, in dsh-routes.json beside magpie's settings, and
// moves only when the user sets the API a model is asked on (Provider's
// ModelAPI, catalog.Model.APIsSet; for a group, the ones set on its
// members) or picks a protocol for every model in dsh's row (dshOnPick,
// which outranks it and leaves it as it was). A model magpie has not kept
// yet takes the route it is written on in the home's files, then the one
// worked out now. A route kept on Gemini's API stays kept where a dsh
// that doesn't speak it is given another for now.

// dshStayRoute is the route a model, or a heading, is kept on.
type dshStayRoute struct {
	// API is the protocol of the route: chat, responses, anthropic or
	// gemini.
	API string `json:"api"`
	// Set is catalog.Model.APIsSet when it was kept (for a heading, its
	// models', dshStaySig): another moves it.
	Set string `json:"set,omitempty"`
	// written says it was read from the home's files, not kept yet: taken
	// whatever is set now.
	written bool
}

// dshStaysPath is where the routes are kept, per dsh home.
func dshStaysPath() string { return filepath.Join(filepath.Dir(provider.Path()), "dsh-routes.json") }

// dshStaysMu is held while dsh-routes.json is written.
var dshStaysMu sync.Mutex

// dshStaysAll is dsh-routes.json, home → key (dshStayKey) → route, shared:
// read only.
func dshStaysAll() map[string]map[string]dshStayRoute {
	m, _ := filememo.Read("dsh routes", dshStaysPath(), func(b []byte) (map[string]map[string]dshStayRoute, error) {
		out := map[string]map[string]dshStayRoute{}
		err := json.Unmarshal(b, &out)
		return out, err
	})
	return m
}

// dshStay keeps fresh's routes for the dsh home holding path.
func dshStay(path string, fresh map[string]dshStayRoute) {
	if len(fresh) == 0 || path == "" {
		return
	}
	home := dshHomeOf(path)
	// files made for another computer (Generate) keep nothing here
	if r := genActive.Load(); r != nil && strings.HasPrefix(home, r.root) {
		return
	}
	// most calls find each kept already: the file isn't read again for them
	kept, news := dshStaysAll()[home], false
	for k, r := range fresh {
		if kept[k] != r {
			news = true
			break
		}
	}
	if !news {
		return
	}
	dshStaysMu.Lock()
	defer dshStaysMu.Unlock()
	p := dshStaysPath()
	// a file that doesn't parse is copied aside before it is written over,
	// and one that can't be read isn't
	if err := lastgood.KeepUnparsed(p, lastgood.Into[map[string]map[string]dshStayRoute]); err != nil {
		log.Printf("dsh-routes.json wasn't written over: %v", err)
		return
	}
	all := map[string]map[string]dshStayRoute{}
	if b, err := os.ReadFile(p); err == nil && json.Unmarshal(b, &all) != nil {
		all = map[string]map[string]dshStayRoute{}
	}
	m := maps.Clone(all[home])
	if m == nil {
		m = map[string]dshStayRoute{}
	}
	changed := false
	for k, r := range fresh {
		if cur, ok := m[k]; !ok || cur != r {
			m[k], changed = r, true
		}
	}
	if !changed {
		return
	}
	all[home] = m
	b, err := json.MarshalIndent(all, "", "  ")
	if err != nil {
		return
	}
	os.MkdirAll(filepath.Dir(p), 0o755)
	// not edit.WriteAtomic: its filememo.Forget would have the round build
	// the catalog again (TestDshRoundBuildsTheCatalogOnce), for a file
	// nothing but this reads
	if err := steady.WriteFile(p, b, 0o600); err != nil {
		log.Printf("keeping dsh's routes: %v", err)
	}
	filememo.Look(p)
}

// dshStays is the routes kept for one dsh home, those written in its files
// read when a model has none kept.
type dshStays struct {
	kept    map[string]dshStayRoute
	written func() map[string]string
}

// dshStaysAt is what is kept for the dsh home holding path. The files are
// not read for a route while a protocol is picked: each model is written
// on the pick's route then.
func dshStaysAt(path string) dshStays {
	if path == "" {
		return dshStays{}
	}
	home := dshHomeOf(path)
	k := dshStays{kept: dshStaysAll()[home]}
	if dshProtocolPick(path) == "" {
		k.written = sync.OnceValue(func() map[string]string { return dshWrittenRoutes(home) })
	}
	return k
}

// of is the route kept for the model or heading of key, with sig the
// APIs set on it now (catalog.Model.APIsSet, dshStaySig): ok false when
// none is kept or another API has been set since.
func (k dshStays) of(key, sig string) (dshStayRoute, bool) {
	if r, ok := k.kept[key]; ok {
		return r, r.Set == sig
	}
	if k.written != nil {
		if api, ok := k.written()[key]; ok {
			return dshStayRoute{API: api, Set: sig, written: true}, true
		}
	}
	return dshStayRoute{}, false
}

// dshStayKey is what a model's route is kept by: its id, or in a list
// headed by provider its heading's route, every model of which goes on
// one (dshOneAPIPerHeading). A heading's key has no "/", which every
// model's and group's id has.
func dshStayKey(m catalog.Model) string {
	if m.Heading == "" {
		return m.ID
	}
	by := dshGroupsKey
	if m.HeadingKey != "" {
		by = dshSlug(m.HeadingKey)
	}
	return dshByPrefix + by
}

// dshStaySig is the APIs set on a heading's models (catalog.Model.APIsSet),
// by model, in order.
func dshStaySig(ms []catalog.Model) string {
	var set []string
	for _, m := range ms {
		if m.APIsSet != "" {
			set = append(set, m.ID+"="+m.APIsSet)
		}
	}
	slices.Sort(set)
	return strings.Join(set, ";")
}

// dshProtoOf is the protocol of the route m goes on (dshRouteOf).
func dshProtoOf(m catalog.Model) string {
	for _, pr := range []provider.Protocol{provider.Gemini, provider.Responses, provider.Anthropic} {
		if slices.Contains(m.APIs, string(pr)) {
			return string(pr)
		}
	}
	return string(provider.Chat)
}

// dshStayAPIs are a model's APIs that put it on the route of api
// (dshRouteOf): none for Chat.
func dshStayAPIs(api string) []string {
	if api == string(provider.Chat) {
		return nil
	}
	return []string{api}
}

// dshOnStays puts models (written in place, each as dshAskedAll gave it)
// on the routes kept for them, and says what is to be kept that isn't:
// models not kept yet, or set on another API since. lost are the keys of
// models whose Gemini's API this dsh can't speak (dshAskedOne): their
// route now is not one to keep.
func dshOnStays(models []catalog.Model, k dshStays, gemini bool, lost map[string]bool) map[string]dshStayRoute {
	sigs := map[string]string{}
	if len(models) > 0 && models[0].Heading != "" {
		heads := map[string][]catalog.Model{}
		for _, m := range models {
			key := dshStayKey(m)
			heads[key] = append(heads[key], m)
		}
		for key, ms := range heads {
			sigs[key] = dshStaySig(ms)
		}
	} else {
		for _, m := range models {
			sigs[m.ID] = m.APIsSet
		}
	}
	fresh := map[string]dshStayRoute{}
	for i := range models {
		key := dshStayKey(models[i])
		sig := sigs[key]
		r, ok := k.of(key, sig)
		switch {
		case ok && r.API == string(provider.Gemini) && !gemini:
			// on the route dshAskedOne gave it for now, kept on Gemini's
		case ok && r.written && gemini && r.API != string(provider.Gemini) && dshProtoOf(models[i]) == string(provider.Gemini):
			// written where a dsh that didn't speak Gemini's API had it
			// (dshAskedOne), and this one does: it goes on Gemini's route
			fresh[key] = dshStayRoute{API: string(provider.Gemini), Set: sig}
		case ok:
			models[i].APIs = dshStayAPIs(r.API)
			if r.written && !lost[key] {
				fresh[key] = dshStayRoute{API: r.API, Set: sig}
			}
		case !lost[key]:
			fresh[key] = dshStayRoute{API: dshProtoOf(models[i]), Set: sig}
		}
	}
	return fresh
}

// dshWrittenRoutes are the routes magpie's models are written on in the
// dsh home dir, as dshStayKey keys them, to protocol: in the profiles'
// patch lists, the home patch and settings.yaml, the first found kept.
// None where magpie's only route is its first (dshKinds[0]): a dsh wired
// before the routes were split has every model there, and each moves to
// its own route once (TestDshSyncMovesAStartToItsModelsRoute).
func dshWrittenRoutes(dir string) map[string]string {
	out := map[string]string{}
	split := false
	add := func(providers *yaml.Node) {
		for _, k := range dshRouteKeys(providers) {
			if dshCanon(k) != dshKinds[0].key {
				split = true
			}
			by, api := dshKeyProto(dshCanon(k))
			if by != "" {
				if _, ok := out[by]; !ok {
					out[by] = api
				}
				continue
			}
			ms := yamlKey(yamlKey(providers, k), "models")
			if ms == nil || ms.Kind != yaml.SequenceNode {
				continue
			}
			for _, m := range ms.Content {
				if id := yamlKey(m, "id"); id != nil && id.Kind == yaml.ScalarNode {
					if _, ok := out[id.Value]; !ok {
						out[id.Value] = api
					}
				}
			}
		}
	}
	for _, f := range append(dshProfiles(dir), dshHomePatch(dir)) {
		_, items, err := dshLook(f)
		if err != nil {
			continue
		}
		for _, it := range items {
			if it.id != dshPiRow {
				continue
			}
			if n, err := dshNodeShared(it); err == nil {
				add(yamlKey(yamlKey(n, "config"), "providers"))
			}
		}
	}
	providers, _ := filememo.Read("dsh settings routes", dshSettings(dir), func(b []byte) (*yaml.Node, error) {
		var doc yaml.Node
		if yaml.Unmarshal(edit.TrimBOM(b), &doc) != nil || len(doc.Content) == 0 {
			return nil, nil
		}
		return yamlKey(yamlKey(doc.Content[0], dshPiRow), "providers"), nil
	})
	add(providers)
	if !split {
		return nil
	}
	return out
}

// dshKeyProto is, for one of magpie's route keys (dshCanon's), the
// heading's key it is the route of (dshStayKey; "" for a route by
// protocol alone) and its protocol.
func dshKeyProto(key string) (by, api string) {
	protos := []string{string(provider.Chat), string(provider.Responses), string(provider.Anthropic), string(provider.Gemini)}
	for i, k := range dshKinds {
		if k.key == key {
			return "", protos[i]
		}
	}
	by, api = key, protos[0]
	for i, k := range dshKinds[1:] {
		if rest, ok := strings.CutSuffix(key, dshBySep+strings.TrimPrefix(k.key, dshRoute+"-")); ok {
			by, api = rest, protos[i+1]
		}
	}
	return by, api
}
