package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/lazyre"
)

// Pi has no subagents of its own; the pi-subagents extension
// (npm pi-subagents, github.com/nicobailon/pi-subagents) gives it them, and
// reads the model every subagent without one of its own runs on from
// subagents.defaultModel in Pi's settings.json (docs/models.md,
// src/agents/agents.js resolveSubagentDefaultModel): a non-empty string,
// "provider/model" taken as written. Unset, a subagent runs on the parent
// session's model. Its own agents (scout, worker, reviewer, oracle…) name
// no model, so the default reaches them all; an agent the user gave a
// model, or subagents.agentOverrides, still wins over it.
const piSubagentKey = "subagents.defaultModel"

// piSubagentsExt matches a Pi package source for pi-subagents:
// npm:pi-subagents, npm:pi-subagents@0.90.0, or a git or path source
// ending in it.
var piSubagentsExt = lazyre.New(`(^|[:/\\])pi-subagents(@[^/\\]*)?(\.git)?(#.*)?$`)

// piSubagentsInstalled says Pi has pi-subagents: listed in settings.json's
// packages (pi install), or in extensions/subagent under the agent folder,
// where its own installer (npx pi-subagents) puts it. A file that can't be
// read is unknown, so not installed.
func piSubagentsInstalled(dir, settings string) bool {
	if piPackageListed(settings, piSubagentsExt.MatchString) {
		return true
	}
	raw, err := os.ReadFile(filepath.Join(dir, "extensions", "subagent", "package.json"))
	if err != nil {
		return false
	}
	var p struct {
		Name string `json:"name"`
	}
	return json.Unmarshal(edit.TrimBOM(raw), &p) == nil && p.Name == "pi-subagents"
}

// piPackageListed says settings.json's "packages" has a source match
// takes: a string, or an object's "source".
func piPackageListed(settings string, match func(string) bool) bool {
	raw, err := os.ReadFile(settings)
	if err != nil {
		return false
	}
	var s struct {
		Packages []json.RawMessage `json:"packages"`
	}
	if json.Unmarshal(edit.TrimBOM(raw), &s) != nil {
		return false
	}
	for _, p := range s.Packages {
		var src string
		if json.Unmarshal(p, &src) != nil {
			var o struct {
				Source string `json:"source"`
			}
			if json.Unmarshal(p, &o) != nil {
				continue
			}
			src = o.Source
		}
		if match(src) {
			return true
		}
	}
	return false
}

// piOnMagpie says v is one of magpie's models as Pi spells it.
func piOnMagpie(v string) bool {
	ref, ok := strings.CutPrefix(v, magpieID+"/")
	return ok && isMagpie(ref)
}

// piSubagentField is the subagents' model pi-subagents reads, offered once
// it is installed (or a model is set there already). One of magpie's
// brings providers.magpie into models.json as the model field does; what
// the user had there before is kept aside and put back when it is reset
// ("Same as model"), or by Disconnect. Reset with nothing kept, the key
// goes, and the subagents object with it when magpie made it.
//
// writeMagpie writes providers.magpie; dropMagpie takes it out when the
// main model isn't on it; models lists what the field offers.
func piSubagentField(at place, id, dir, path string, writeMagpie, dropMagpie func() error, models func(cur string) []Option) Field {
	was := at.key(id + ".subagent.was")
	made := at.key(id + ".subagent.made")
	get := func() string { v, _ := edit.GetJSON(path, piSubagentKey); return v }
	return Field{
		Key: "subagent", Label: "subagents", Quiet: true, Follows: "model",
		Get: get,
		Set: func(v string) error {
			cur := get()
			if v == "" {
				if piOnMagpie(cur) {
					v = unstash(was)
				}
				forget(was)
				if v == "" {
					if err := edit.DelJSON(path, piSubagentKey); err != nil {
						return err
					}
					if unstash(made) == "1" {
						if raw, ok := edit.GetJSONRaw(path, "subagents"); ok && strings.TrimSpace(raw) == "{}" {
							if err := edit.DelJSON(path, "subagents"); err != nil {
								return err
							}
						}
					}
					forget(made)
				} else if err := edit.SetJSON(path, edit.KV{Path: piSubagentKey, Value: v}); err != nil {
					return err
				}
				if piOnMagpie(cur) {
					return dropMagpie()
				}
				return nil
			}
			if piOnMagpie(v) {
				if !piOnMagpie(cur) {
					// the user's own, put back on reset
					stash(map[string]string{was: cur})
					if _, ok := edit.GetJSONRaw(path, "subagents"); !ok {
						stash(map[string]string{made: "1"})
					}
				}
				if err := writeMagpie(); err != nil {
					return err
				}
			} else {
				// a model of the user's own is theirs from now on
				forget(was, made)
			}
			if err := edit.SetJSON(path, edit.KV{Path: piSubagentKey, Value: v}); err != nil {
				return err
			}
			if piOnMagpie(cur) && !piOnMagpie(v) {
				return dropMagpie()
			}
			return nil
		},
		Options: func(cur map[string]string) []Option {
			if cur["subagent"] == "" && !piSubagentsInstalled(dir, path) {
				return nil
			}
			return models(cur["subagent"])
		},
	}
}
