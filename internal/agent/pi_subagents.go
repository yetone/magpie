package agent

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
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
	raw, err := edit.Read(settings)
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
// writeMagpie writes providers.magpie; models lists what the field offers.
// The provider stays when the last field leaves magpie: Pi sessions started
// with --model magpie/... still need its catalog, as they do when the main
// model is cleared (#8392). Disconnect takes it out (Unwire).
func piSubagentField(at place, id, dir, path string, writeMagpie func() error, models func(cur string) []Option) Field {
	was := at.key(id + ".subagent.was")
	made := at.key(id + ".subagent.made")
	gone := at.key(id + ".subagent.gone")
	get := func() string { v, _ := edit.GetJSON(path, piSubagentKey); return v }
	return Field{
		Key: "subagent", Label: "subagents", Quiet: true, Follows: "model",
		Get: get,
		// the pick a sync took off, its model no longer given to Pi
		// (piSubagentSynced), for the row to show until it is back
		Gone: func() string { return piSubagentGoneLoad(gone).Pick },
		// one of Pi's own models is the user's, Disconnect leaves it
		// (#8551); anything under magpie's provider is magpie's, a group
		// since deleted too
		OwnValue: func(v string) bool { return v != "" && !strings.HasPrefix(v, magpieID+"/") },
		Set: func(v string) error {
			cur := get()
			// a pick since is the one that holds (a sync saves its own
			// after it); what the sync left, moved to a renamed
			// provider's or group's new id, is no pick (#9115)
			if g := piSubagentGoneLoad(gone); v == "" || v != g.Left {
				at.forget(gone)
			}
			// anything under magpie's provider is magpie's, one whose
			// provider or group is gone too: what it replaced is the
			// user's, never it
			onMagpie := strings.HasPrefix(cur, magpieID+"/")
			if v == "" {
				if onMagpie {
					v = at.unstash(was)
				}
				at.forget(was)
				if v == "" {
					if err := edit.DelJSON(path, piSubagentKey); err != nil {
						return err
					}
					if err := piDropMade(at, path, made); err != nil {
						return err
					}
				} else if err := edit.SetJSON(path, edit.KV{Path: piSubagentKey, Value: v}); err != nil {
					return err
				}
				return nil
			}
			if piOnMagpie(v) {
				if !onMagpie {
					// the user's own, put back on reset
					at.stash(map[string]string{was: cur})
					if !edit.HasJSON(path, "subagents") {
						at.stash(map[string]string{made: "1"})
					}
				}
				if err := writeMagpie(); err != nil {
					return err
				}
			} else {
				// a model of the user's own is theirs from now on; the
				// subagents object magpie made stays magpie's, so a reset
				// to the model's own takes it out again (#8551)
				at.forget(was)
			}
			if err := edit.SetJSON(path, edit.KV{Path: piSubagentKey, Value: v}); err != nil {
				return err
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

// piSubagentThinkingKey is the thinking level pi-subagents gives a
// subagent whose agent sets none of its own (README "defaultThinking",
// src/agents/agents.js): off, minimal, low, medium, high, xhigh or max, as
// Pi's own levels. Its scout, worker, reviewer and the other builtins name
// a level, so they keep theirs; delegate and the user's own agents without
// one take it, and agentOverrides or a run's ":level" still win. It holds
// with or without subagents.defaultModel, so it is offered on its own.
const piSubagentThinkingKey = "subagents.defaultThinking"

// piSubagentEffortField is the level pi-subagents runs its subagents at.
// The subagents object it is written in may be one magpie made (made, the
// model's stash too), which goes when the last of magpie's keys does.
func piSubagentEffortField(at place, id, dir, path string) Field {
	made := at.key(id + ".subagent.made")
	get := func() string { v, _ := edit.GetJSON(path, piSubagentThinkingKey); return v }
	return Field{
		Key: "subagent_effort", Label: "subagent effort", Quiet: true,
		Get: get,
		Set: func(v string) error {
			if v == get() {
				return nil
			}
			if v == "" {
				if err := edit.DelJSON(path, piSubagentThinkingKey); err != nil {
					return err
				}
				return piDropMade(at, path, made)
			}
			if !slices.Contains(piLevels, v) {
				return fmt.Errorf("%q is not one of Pi's thinking levels", v)
			}
			if !edit.HasJSON(path, "subagents") {
				at.stash(map[string]string{made: "1"})
			}
			return edit.SetJSON(path, edit.KV{Path: piSubagentThinkingKey, Value: v})
		},
		Options: func(cur map[string]string) []Option {
			if cur["subagent_effort"] == "" && !piSubagentsInstalled(dir, path) {
				return nil
			}
			return static(piLevels...)
		},
	}
}

// piDropMade takes out the subagents object magpie made once nothing is
// left in it; one with a key of the user's, or theirs from the start, stays.
func piDropMade(at place, path, made string) error {
	if at.stashShared()[made] != "1" {
		return nil
	}
	raw, ok := edit.GetJSONRaw(path, "subagents")
	if ok && strings.TrimSpace(raw) != "{}" {
		return nil
	}
	at.forget(made)
	if !ok {
		return nil
	}
	return edit.DelJSON(path, "subagents")
}

// A subagent model on magpie that magpie no longer gives Pi (its provider
// deleted, turned off or renamed, the model deselected, a group gone) is
// one pi-subagents refuses: 0.90.0 throws "Unknown subagent model" for a
// model its registry (models.json, or pi-magpie's live list) doesn't have
// before any request is made (src/runs/shared/model-resolution.js), so
// every subagent run fails and no gateway fallback is ever asked (netube99
// on X). Reseat moves the field when a provider is changed in magpie, but
// any other way of losing the model left it there.
//
// So after the catalog sync, such a model is taken off: to the same model
// from a provider magpie still gives Pi, else to the field's default (what
// the user had before magpie's, else no key, which runs the subagents on
// the lead's model). The pick is remembered (<id>.subagent.gone), shown on
// the field (Gone), and put back once Pi is given that model again, while
// the field still holds what the sync left. A pick of the user's since
// forgets it. When magpie's list can't be read, nothing is taken off.

// piSubagentGone is the subagent model a sync took off, and what it left.
type piSubagentGone struct {
	Pick string `json:"pick"`
	Left string `json:"left,omitempty"`
}

func piSubagentGoneLoad(key string) piSubagentGone {
	var g piSubagentGone
	if raw := stashShared()[key]; raw != "" {
		json.Unmarshal([]byte(raw), &g)
	}
	return g
}

func piSubagentGoneSave(key string, g piSubagentGone) {
	v := ""
	if g.Pick != "" {
		b, _ := json.Marshal(g)
		v = string(b)
	}
	stash(map[string]string{key: v})
}

// piSubagentGoneRename moves a remembered pick, and what the sync left in
// its place, off a renamed provider.
func piSubagentGoneRename(key, from, to string) {
	piSubagentGoneRenamed(key, func(ref string) (string, bool) {
		if rest, ok := strings.CutPrefix(ref, from+"/"); ok && from != to {
			return to + "/" + rest, true
		}
		return "", false
	})
}

// piSubagentGoneRenamed moves the remembered pick and what the sync left
// to the refs renamed maps them to (magpie's ref, as renameRefs gives it),
// each with its thinking level. Both move: a Left on the old id reads as
// the user's change at the next sync, which forgets the pick (#9115).
func piSubagentGoneRenamed(key string, renamed func(ref string) (string, bool)) {
	g := piSubagentGoneLoad(key)
	if g.Pick == "" {
		return
	}
	move := func(v string) (string, bool) {
		bare := piBare(v)
		ref, ok := strings.CutPrefix(bare, magpieID+"/")
		if !ok {
			return v, false
		}
		now, ok := renamed(ref)
		if !ok {
			return v, false
		}
		return magpieID + "/" + now + strings.TrimPrefix(v, bare), true
	}
	pick, a := move(g.Pick)
	left, b := move(g.Left)
	if a || b {
		piSubagentGoneSave(key, piSubagentGone{Pick: pick, Left: left})
	}
}

// piOfferedOne is v as offered keys it: magpie/<id> lowercased, its
// thinking level off; "" for a value not on magpie's provider.
func piOfferedOne(v string) string {
	v = strings.ToLower(piBare(strings.TrimSpace(v)))
	if !strings.HasPrefix(v, magpieID+"/") {
		return ""
	}
	return v
}

// piSubagentSynced catches a's subagents' model up with offered, the
// models Pi is given as magpie/<id> lowercased (nil: unknown); options is
// what the field offers, mem the stash key of the pick taken off. It sets
// the field as a pick does (Apply), so magpie's record follows and the
// row reads no drift to set the gone model again.
func piSubagentSynced(a *Agent, offered map[string]bool, options func(cur string) []Option, mem string) error {
	f := a.Field("subagent")
	if f == nil || offered == nil {
		return nil
	}
	cur := f.Get()
	g := piSubagentGoneLoad(mem)
	if g.Pick != "" && cur != g.Left {
		// changed since, by the user or another program: theirs now
		g = piSubagentGone{}
		piSubagentGoneSave(mem, g)
	}
	if g.Pick != "" && offered[piOfferedOne(g.Pick)] {
		if err := a.Apply(f.Key, g.Pick); err != nil {
			return err
		}
		piSubagentGoneSave(mem, piSubagentGone{})
		return nil
	}
	one := piOfferedOne(cur)
	if one == "" || offered[one] {
		return nil
	}
	if g.Pick == "" {
		g.Pick = cur
	}
	left := ""
	bare := piBare(cur)
	if ref, ok := strings.CutPrefix(bare, magpieID+"/"); ok {
		if o := sameModel(options(cur), ref, "pi"); o.Ref != "" && offered[piOfferedOne(o.Value)] {
			left = o.Value + strings.TrimPrefix(cur, bare)
		}
	}
	if err := a.Apply(f.Key, left); err != nil {
		return err
	}
	g.Left = f.Get()
	log.Printf("Pi subagents: %s is no longer given to Pi, now %s", cur, orDefault(g.Left))
	piSubagentGoneSave(mem, g)
	return nil
}
