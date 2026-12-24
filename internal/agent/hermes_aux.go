package agent

import (
	"encoding/json"
	"strings"

	"github.com/yetone/magpie/internal/edit"
)

// hermesAuxKey begins the key of a field of Hermes's side-task models
// (hermesAuxFields): "aux:<task>"
const hermesAuxKey = "aux:"

// hermesAuxSlots are the side tasks Hermes's own picker (`hermes model` ›
// Configure auxiliary models, hermes_cli/main_provider_setup.py _AUX_TASKS)
// sets a model for, by the key and name it gives each: an
// auxiliary.<task> block of config.yaml, and Delegation, the top-level
// delegation block its subagents read (agent/subagents/config.py). The
// blocks Hermes keeps in its defaults but leaves out of that picker
// (goal_judge, monitor, MoA's) are left to Hermes (kawa_tsura on X: only
// the chat model could be set).
var hermesAuxSlots = []struct{ key, label string }{
	{"vision", "Vision"},
	{"compression", "Compression"},
	{"approval", "Approval"},
	{"mcp", "MCP"},
	{"title_generation", "Title generation"},
	{"review", "Review"},
	{"memory_query_rewrite", "Memory query rewrite"},
	{"tts_audio_tags", "TTS audio tags"},
	{"voice_chat", "Voice chat"},
	{"triage_specifier", "Triage specifier"},
	{"kanban_decomposer", "Kanban decomposer"},
	{"profile_describer", "Profile describer"},
	{"curator", "Curator"},
	{"group_router", "Group router"},
	{"delegation", "Delegation"},
}

// hermesAuxBlock is where a side task's route is in config.yaml
func hermesAuxBlock(task string) string {
	if task == "delegation" {
		return "delegation"
	}
	return "auxiliary." + task
}

// hermesAuxRoute are the keys of a block that say where its requests go:
// the four Hermes's picker writes (_save_aux_choice) and the credential
// pointers and API mode its route guard takes out with them when the
// route changes (config_route_guard.py). A base_url left there would win
// over the provider, and a key or API mode would be the old endpoint's.
var hermesAuxRoute = []string{"provider", "model", "base_url", "api_key", "api", "key_env", "api_key_env", "api_mode"}

// hermesAuxFields are a model picker for each of Hermes's side tasks, in
// the config at path. One of magpie's models puts the block on magpie's
// entry that serves it (hermesRoute), the model as magpie names it, with
// no address or key of its own, so Hermes's resolver takes the entry's
// (auxiliary_client.py _resolve_named_custom_branch; for delegation the
// runtime provider, as for the chat model). What the block had is kept,
// and unset, or Disconnect, puts it back as it was; a block nobody picks
// for here is never written (the user's own Vision model stays theirs).
func hermesAuxFields(at place, path string) []Field {
	out := make([]Field, 0, len(hermesAuxSlots))
	for _, s := range hermesAuxSlots {
		out = append(out, hermesAuxField(at, path, s.key, s.label))
	}
	return out
}

func hermesAuxField(at place, path, task, label string) Field {
	blk := hermesAuxBlock(task)
	k := "hermes:" + at.real(path) + ":" + blk
	route := func() map[string]string {
		m := edit.GetYAMLMap(path, blk)
		out := map[string]string{}
		for _, r := range hermesAuxRoute {
			if v, ok := m[r]; ok {
				out[r] = v
			}
		}
		return out
	}
	return Field{
		Key: hermesAuxKey + task, Label: label, Quiet: true,
		Get: func() string {
			m := edit.GetYAMLMap(path, blk)
			p, model := strings.TrimSpace(m["provider"]), strings.TrimSpace(m["model"])
			if model != "" && hermesOurs(p) {
				return magpieID + "/" + model
			}
			// "auto" is Hermes's word for none set (and for delegation,
			// the parent's model)
			if strings.EqualFold(model, "auto") {
				model = ""
			}
			if strings.EqualFold(p, "auto") {
				p = ""
			}
			if model != "" {
				return model
			}
			return p
		},
		Set: func(v string) error {
			cur := route()
			if ref, ok := strings.CutPrefix(v, magpieID+"/"); ok && isMagpie(ref) {
				if !hermesOurs(cur["provider"]) {
					// as it was, keys it didn't have too ("{}")
					b, _ := json.Marshal(cur)
					at.stash(map[string]string{k: string(b)})
				}
				if err := hermesPut(at, path, true); err != nil {
					return err
				}
				var del []string
				for _, r := range hermesAuxRoute[2:] {
					if _, ok := cur[r]; ok {
						del = append(del, blk+"."+r)
					}
				}
				if len(del) > 0 {
					if err := edit.DelYAML(path, del...); err != nil {
						return err
					}
				}
				return edit.SetYAML(path,
					edit.KV{Path: blk + ".provider", Value: hermesRoute(path, ref)},
					edit.KV{Path: blk + ".model", Value: ref},
				)
			}
			if hermesOurs(cur["provider"]) {
				if err := hermesAuxBack(path, blk, cur, at.unstash(k)); err != nil {
					return err
				}
			}
			// unset: what Hermes had there stays
			if v == "" {
				return nil
			}
			return edit.SetYAML(path, edit.KV{Path: blk + ".model", Value: v})
		},
		Options: func(map[string]string) []Option {
			return withVia(nil, "hermes", magpieID+"/")
		},
	}
}

// hermesAuxBack puts the block blk back as it was before magpie (was, its
// route keys as JSON): magpie's route out, the user's in. With nothing
// kept (a pick an older magpie made, a stash lost), magpie's route goes
// and Hermes takes its own default, auto.
func hermesAuxBack(path, blk string, cur map[string]string, was string) error {
	var del []string
	for r := range cur {
		del = append(del, blk+"."+r)
	}
	if err := edit.DelYAML(path, del...); err != nil {
		return err
	}
	var back map[string]string
	if json.Unmarshal([]byte(was), &back) != nil || len(back) == 0 {
		return nil
	}
	var kvs []edit.KV
	for _, r := range hermesAuxRoute {
		if v, ok := back[r]; ok {
			kvs = append(kvs, edit.KV{Path: blk + "." + r, Value: v})
		}
	}
	return edit.SetYAML(path, kvs...)
}

// hermesAuxReroute is hermesReroute for the side tasks: each on one of
// magpie's entries goes under the one that serves its model now.
func hermesAuxReroute(path string) error {
	var kvs []edit.KV
	for _, s := range hermesAuxSlots {
		blk := hermesAuxBlock(s.key)
		m := edit.GetYAMLMap(path, blk)
		p, model := m["provider"], strings.TrimSpace(m["model"])
		if !hermesOurs(p) || model == "" {
			continue
		}
		if to := hermesRoute(path, model); to != p {
			kvs = append(kvs, edit.KV{Path: blk + ".provider", Value: to})
		}
	}
	if len(kvs) == 0 {
		return nil
	}
	return edit.SetYAML(path, kvs...)
}
