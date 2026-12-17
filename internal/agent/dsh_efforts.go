package agent

import (
	"encoding/json"
	"maps"
	"slices"

	"github.com/yetone/magpie/internal/settings"
	"gopkg.in/yaml.v3"
)

// dshEffortsWantedKey is where the stash keeps the reasoningEfforts magpie has
// wanted on dsh's routes, as JSON: {model: [canonical, …]}, newest last, with
// "" when magpie omitted reasoningEfforts. Routes written for another computer
// (Generate, isGenKey) keep theirs under gw, matching dshOutputsKept.
func dshEffortsWantedKey(gw string) string {
	path := "dsh:routes"
	if isGenKey(gw) {
		path += "@" + gw
	}
	return "effort:" + path + ":wanted"
}

// dshEffortsCanon turns a model's reasoningEfforts YAML node into a canonical
// string (compact JSON with sorted keys for a mapping, or "false") and reports
// whether it matches @deepseek-ai/dsh-llm-pi-ai's schema: false, or a mapping
// of thinking levels to non-empty strings (plus optional null for "off") with
// at least one level beyond "off". Absent or invalid nodes return ("", false).
func dshEffortsCanon(n *yaml.Node) (string, bool) {
	if n == nil {
		return "", false
	}
	if n.Kind == yaml.ScalarNode && n.ShortTag() == "!!bool" && n.Value == "false" {
		return "false", true
	}
	if n.Kind != yaml.MappingNode || len(n.Content) == 0 {
		return "", false
	}
	m := make(map[string]*string, len(n.Content)/2)
	hasNonOff := false
	for j := 0; j+1 < len(n.Content); j += 2 {
		k, v := n.Content[j], n.Content[j+1]
		if k.Kind != yaml.ScalarNode || k.Value == "" {
			return "", false
		}
		switch {
		case v.Kind == yaml.ScalarNode && v.ShortTag() == "!!null":
			if k.Value != "off" {
				return "", false
			}
			m[k.Value] = nil
		case v.Kind == yaml.ScalarNode && v.ShortTag() == "!!str" && v.Value != "":
			s := v.Value
			m[k.Value] = &s
			if k.Value != "off" {
				hasNonOff = true
			}
		default:
			return "", false
		}
	}
	if !hasNonOff {
		return "", false
	}
	b, err := json.Marshal(m)
	if err != nil {
		return "", false
	}
	return string(b), true
}

func dshRouteAPI(r *yaml.Node) string {
	if v := yamlKey(r, "api"); v != nil && v.Kind == yaml.ScalarNode {
		return v.Value
	}
	return ""
}

func dshFindModelNode(route *yaml.Node, id string) *yaml.Node {
	if route == nil || route.Kind != yaml.MappingNode {
		return nil
	}
	ms := yamlKey(route, "models")
	if ms == nil || ms.Kind != yaml.SequenceNode {
		return nil
	}
	for _, m := range ms.Content {
		if v := yamlKey(m, "id"); v != nil && v.Value == id {
			return m
		}
	}
	return nil
}

// dshEffortSetIn reports whether the user explicitly configured reasoning
// levels for id in magpie, which overrides a hand edit in dsh's file.
func dshEffortSetIn(s settings.Settings, id string) bool {
	if _, ok := s.ModelEfforts[id]; ok {
		return true
	}
	if _, ok := s.ModelEffortOverrides[id]; ok {
		return true
	}
	return s.ModelReasonless[id]
}

func dshReadEffortsWanted(key string) map[string][]string {
	rec := map[string][]string{}
	if v := stashShared()[key]; v != "" && json.Unmarshal([]byte(v), &rec) != nil {
		return map[string][]string{}
	}
	return rec
}

// dshEffortsKept keeps a reasoningEfforts the user enabled or edited on one of
// magpie's models in dsh's Models page or by hand (rgb_cn on X: toggling
// "推理等级" on a custom model with no catalog efforts was reverted on the next
// 30s KeepDshWired round). Each route is matched against its prior node cur
// first and then other routes of magpie's in prev (so moving a model when
// Provider before model names changes preserves it), only while the wire api
// stays the same (so xhigh/max never cross onto google-generative-ai, where
// pi-ai rejects them).
//
// Like outputsKept, unknown models (no stash record yet) are treated as
// magpie's, and omitted reasoningEfforts is recorded as "" so a subsequent
// toggle-on in dsh is recognized as the user's. A field removed in the file is
// never kept as empty (dsh deletes it when toggling off, and settings.yaml is
// rebuilt from scratch after dsh imports it); an explicit false is kept.
// Explicit ModelEfforts, ModelEffortOverrides or ModelReasonless in magpie win.
func dshEffortsKept(routes []yaml.Node, curs, prev []*yaml.Node, gw string) {
	hasAny := false
	for i := range routes {
		if ms := yamlKey(&routes[i], "models"); ms != nil && len(ms.Content) > 0 {
			hasAny = true
			break
		}
	}
	if !hasAny {
		return
	}
	key := dshEffortsWantedKey(gw)
	rec := dshReadEffortsWanted(key)
	next := map[string][]string{}
	var s *settings.Settings

	findHave := func(cur *yaml.Node, api, id string) (*yaml.Node, string, bool) {
		if api == "" {
			return nil, "", false
		}
		if cur != nil && dshRouteAPI(cur) == api {
			if m := dshFindModelNode(cur, id); m != nil {
				n := yamlKey(m, "reasoningEfforts")
				c, ok := dshEffortsCanon(n)
				return n, c, ok
			}
		}
		for _, p := range prev {
			if p == nil || p == cur || dshRouteAPI(p) != api {
				continue
			}
			if m := dshFindModelNode(p, id); m != nil {
				n := yamlKey(m, "reasoningEfforts")
				c, ok := dshEffortsCanon(n)
				return n, c, ok
			}
		}
		return nil, "", false
	}

	for i := range routes {
		api := dshRouteAPI(&routes[i])
		ms := yamlKey(&routes[i], "models")
		if ms == nil || ms.Kind != yaml.SequenceNode {
			continue
		}
		for _, m := range ms.Content {
			idNode := yamlKey(m, "id")
			if idNode == nil || idNode.Value == "" {
				continue
			}
			id := idNode.Value
			want, _ := dshEffortsCanon(yamlKey(m, "reasoningEfforts"))
			was, known := rec[id]
			if known {
				if haveNode, have, ok := findHave(curs[i], api, id); ok && have != want && !slices.Contains(was, have) {
					if s == nil {
						l := settings.Load()
						s = &l
					}
					if !dshEffortSetIn(*s, id) {
						yamlSetKey(m, "reasoningEfforts", yamlCopy(haveNode))
					}
				}
			}
			if curNext, seen := next[id]; seen {
				was = curNext
			}
			if !slices.Contains(was, want) {
				was = append(slices.Clone(was), want)
				if len(was) > outputsRemembered {
					was = was[len(was)-outputsRemembered:]
				}
			}
			next[id] = was
		}
	}
	if !maps.EqualFunc(rec, next, slices.Equal) {
		b, _ := json.Marshal(next)
		if len(next) == 0 {
			b = nil
		}
		stash(map[string]string{key: string(b)})
	}
}

// dshProfilesEfforts carries hand-edited reasoningEfforts from the profiles'
// patch lists (web first) into settings.yaml's providers, mirroring
// dshProfilesCompat so a dsh restart importing settings.yaml does not overwrite
// reasoningEfforts the user set in dsh's Models page. It reads the stash record
// written by dshEffortsKept without modifying it.
func dshProfilesEfforts(dir string, providers *yaml.Node, gw string) {
	if providers == nil || providers.Kind != yaml.MappingNode {
		return
	}
	rkeys := dshRouteKeys(providers)
	if len(rkeys) == 0 {
		return
	}
	rec := dshReadEffortsWanted(dshEffortsWantedKey(gw))
	if len(rec) == 0 {
		return
	}
	var sources []*yaml.Node
	for _, f := range dshProfiles(dir) {
		_, items, err := dshRead(f)
		if err != nil {
			continue
		}
		i := dshConfigIndex(items, dshPiRow)
		if i < 0 {
			continue
		}
		n, err := dshNode(items[i])
		if err != nil {
			continue
		}
		from := yamlKey(yamlKey(n, "config"), "providers")
		if from == nil || from.Kind != yaml.MappingNode {
			continue
		}
		for _, k := range dshRouteKeys(from) {
			if r := yamlKey(from, k); r != nil && r.Kind == yaml.MappingNode {
				sources = append(sources, r)
			}
		}
	}
	if len(sources) == 0 {
		return
	}
	var s *settings.Settings
	for _, rk := range rkeys {
		route := yamlKey(providers, rk)
		if route == nil || route.Kind != yaml.MappingNode {
			continue
		}
		api := dshRouteAPI(route)
		if api == "" {
			continue
		}
		ms := yamlKey(route, "models")
		if ms == nil || ms.Kind != yaml.SequenceNode {
			continue
		}
		for _, m := range ms.Content {
			idNode := yamlKey(m, "id")
			if idNode == nil || idNode.Value == "" {
				continue
			}
			id := idNode.Value
			was, known := rec[id]
			if !known {
				continue
			}
			want, hasWant := dshEffortsCanon(yamlKey(m, "reasoningEfforts"))
			if hasWant && !slices.Contains(was, want) {
				continue // already carrying a hand edit from settings.yaml
			}
			for _, src := range sources {
				if dshRouteAPI(src) != api {
					continue
				}
				sm := dshFindModelNode(src, id)
				if sm == nil {
					continue
				}
				haveNode := yamlKey(sm, "reasoningEfforts")
				have, ok := dshEffortsCanon(haveNode)
				if !ok || have == want || slices.Contains(was, have) {
					continue
				}
				if s == nil {
					l := settings.Load()
					s = &l
				}
				if !dshEffortSetIn(*s, id) {
					yamlSetKey(m, "reasoningEfforts", yamlCopy(haveNode))
				}
				break
			}
		}
	}
}
