package gui

import (
	"cmp"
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
	out := []modelRef{}
	names := map[string]map[string]string{}
	serving := gateway.ServingAll(kind)
	for _, ref := range serving {
		pid, id, _ := strings.Cut(ref, "/")
		p, err := provider.Find(pid)
		if err != nil || p.APIModelHidden(id) && ref != picked {
			continue
		}
		if names[pid] == nil {
			names[pid] = map[string]string{}
			for _, m := range p.AudioModels() {
				names[pid][m.ID] = m.Name
			}
		}
		out = append(out, modelRef{ID: ref, Name: cmp.Or(names[pid][id], id), Provider: p.ID, PName: p.Name, Icon: p.Icon})
	}
	// judged against the one list above, not one listed again a group
	audio := gateway.AudioGroupsIn(kind, serving)
	for _, g := range provider.Groups() {
		if ref := g.Ref(); !g.Hidden && !g.Disabled && audio(ref) {
			out = append(out, modelRef{ID: ref, Name: cmp.Or(g.Name, g.ID), PName: g.ID})
		}
	}
	return out
}
