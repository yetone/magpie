package gateway

import (
	"net/http"
	"strings"

	"github.com/yetone/magpie/internal/provider"
)

// agySubagentPick is what is done with the model of an Antigravity CLI
// request: nil unless it names one of agy's own Gemini models and a model
// is set for agy's subagents (provider.AgySubagentModel). On magpie's
// launch agy's lead is on a custom model, whose name is magpie's id
// (provider/model); its subagents' tiers and swarm
// workers can name only agy's built-in models, which reach the gateway
// by their bare Gemini names (gemini-3.8-flash for flash, gemini-4-argon
// for pro, a swarm worker's gemini-4-hydrogen …, agy 1.5.19), the level
// a swarm model's name carries sent as its thinkingLevel. Those go on the
// model set, their level with them. A lead the user put on one of agy's
// own models with /model goes there too: its requests read the same.
// named is the catalog id asked for, resolved where it would go now; a
// model set that is disabled, not served or not the gateway key's leaves
// the request as asked, and the pick says why, as Desktop's does
// (desktopSubagentPick). The cheap checks come first: another agent's
// request, or agy's on a magpie model, reads no settings.
func agySubagentPick(r *http.Request, agent string, proto provider.Protocol, named, resolved string) *SubagentPick {
	if agent != "agy" || proto != provider.Gemini || !agyOwnModel(named) {
		return nil
	}
	to := provider.AgySubagentModel()
	if to == "" || to == named || to == resolved {
		return nil
	}
	pick := &SubagentPick{Asked: named, To: to}
	if _, off := idOff(to); off {
		pick.Kept = "it is disabled in magpie"
		return pick
	}
	if why := provider.Unserved(to); why != "" {
		pick.Kept = why
		return pick
	}
	if who, held := keyHolds(r); held || withGatewayKey(r) {
		g, ms, isGroup := provider.FindGroup(to)
		p, model, ok := provider.Resolve(to)
		if isGroup && !groupGiven(r, who, held, g, ms) || held && !isGroup && (!ok || !modelAllowed(who, p, model)) {
			pick.Kept = "the gateway key may not use it"
		}
	}
	return pick
}

// agyOwnModel says name is one of agy's own models as its requests name
// them: a bare Gemini name, never a custom model of magpie's, whose name
// is provider/model.
func agyOwnModel(name string) bool {
	name = strings.TrimPrefix(name, "models/")
	return strings.HasPrefix(strings.ToLower(name), "gemini-") && !strings.Contains(name, "/")
}
