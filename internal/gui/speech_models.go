package gui

import (
	"cmp"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
)

// audioRefs are the models Settings › Models › Speech offers for kind's
// API (catalog.ServesTranscription, catalog.ServesSpeech): every one a
// provider that is on serves, in the order Automatic takes them
// (gateway.ServingAll), named as the provider names them (AudioModels), then
// the routing groups with such a member, as Images lists those that draw.
// One unticked in its provider's editor (provider.HiddenAPIModels) is
// left out, but the one picked, as Images keeps its hidden pick.
func audioRefs(kind, picked string) []modelRef {
	_, _, _, out := audioSettings(kind, picked)
	return out
}

// audioSettings builds Settings › Models › Speech's auto pick, missing
// indicator, last day (gateway.AudioEnding) and model list for kind from a
// single ServingAll(kind) scan.
func audioSettings(kind, picked string) (auto, missing string, ends *gateway.Ending, out []modelRef) {
	out = []modelRef{}
	names := map[string]map[string]string{}
	serving := gateway.ServingAll(kind)
	auto = gateway.FirstServingIn(serving)
	ends = gateway.AudioEnding(kind, picked, serving)
	list := func(ref string) {
		pid, id, _ := strings.Cut(ref, "/")
		p, err := provider.Find(pid)
		if err != nil || p.APIModelHidden(id) && ref != picked {
			return
		}
		if names[pid] == nil {
			names[pid] = map[string]string{}
			for _, m := range p.AudioModels() {
				names[pid][m.ID] = m.Name
			}
		}
		out = append(out, modelRef{ID: ref, Name: cmp.Or(names[pid][id], id), Provider: p.ID, PName: p.Shown(), Icon: p.Icon})
	}
	servingLower := make(map[string]struct{}, len(serving))
	for _, ref := range serving {
		servingLower[strings.ToLower(ref)] = struct{}{}
		list(ref)
	}
	// judged against the one list above, not one listed again a group
	audio := gateway.AudioGroupsIn(kind, serving)
	missing = gateway.AudioMissingIn(kind, picked, serving, audio)
	// a pick whose vendor ended it and lists it no more is still the pick,
	// named as such
	if ends != nil && ends.Past && missing == "" && picked != "" && !slices.Contains(serving, picked) {
		list(picked)
	}
	hasServesNone, hasPlugin := false, false
	for _, p := range provider.All() {
		if !p.On() || p.DecideOnly() {
			continue
		}
		if p.ServesNone() {
			hasServesNone = true
		}
		if p.IsPlugin() {
			hasPlugin = true
		}
	}
	if len(serving) == 0 && !hasServesNone {
		return auto, missing, ends, out
	}
	canSkipFlat := !hasServesNone && !hasPlugin
	for _, g := range provider.Groups() {
		if g.Hidden || g.Disabled {
			continue
		}
		if canSkipFlat && len(g.Match) == 0 && !groupMayServe(g.Members, servingLower) {
			continue
		}
		if ref := g.Ref(); audio(ref) {
			out = append(out, modelRef{ID: ref, Name: cmp.Or(g.Name, g.ID), PName: g.ID})
		}
	}
	return auto, missing, ends, out
}

// groupMayServe reports whether any direct member of a flat group (no Match
// patterns, no ServesNone or plugin providers) could resolve to servingLower.
func groupMayServe(members []string, servingLower map[string]struct{}) bool {
	for _, id := range members {
		if strings.HasPrefix(id, provider.GroupPrefix) || !strings.Contains(id, "/") || strings.ContainsAny(id, ":#") {
			return true
		}
		if _, ok := servingLower[strings.ToLower(id)]; ok {
			return true
		}
	}
	return false
}
