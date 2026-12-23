package agent

import (
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
)

// piLife is how long a model's prompt cache is known to last, in seconds,
// for each of Pi's retention tiers, 0 where it isn't known.
type piLife struct {
	short, long int
	// costly: Pi's replay of a request isn't the cheap cache read it takes
	// it for, or magpie can't tell that it is (piReplayCostly)
	costly bool
}

// piPromptCache is the promptCache the model or routing group id declares
// in Pi's models.json, asked on api; nil for none. Pi's cacheWarming (on
// while idle unless turned off) sends a model's last request again, asked
// for one token, shortly before the lifetime declared here runs out, so a
// lifetime is declared only where the vendor publishes one, at the short
// end of what it says, and where that replay reaches the vendor as one
// token and reads the cache the request wrote. A model with none is only
// not warmed: Pi's notices.cacheMisses goes by a call's usage and cost.
func piPromptCache(id, api string) map[string]any {
	var l piLife
	if provider.IsGroupRef(id) {
		// Drift asks this of every group on each /api/drift poll: the
		// members are found once while the files stay the same
		l = provider.Kept("pi prompt cache "+api+" "+id, func() piLife { return piGroupLife(id, api) })
	} else if p, model, ok := provider.Resolve(id); ok && !(piSeveral(p) && piGoesRound(p.Routing, p.Affinity)) && !piFallsToCostly(p, api) {
		l = piLifeOf(p, model, api, true)
	}
	if l.costly || l.short == 0 {
		return nil
	}
	c := map[string]any{"short": l.short}
	if l.long > 0 {
		c["long"] = l.long
	}
	return c
}

// piGroupLife is a routing group's: any member may answer the request and
// its replay, so one whose replay is costly, or can't be told not to be,
// leaves the group none (#11199), and the group's is the shortest its
// members have. A member with no known lifetime leaves it none too, but
// beside a Claude the group keeps Claude's five minutes, which it was given
// for the turns Claude answers (#5037). Long stays out: the gateway marks an
// hour only where a session's turns are often far apart, so it isn't always
// true. The members are the ones a request may go to now, those of a group
// in the group among them: one switched off isn't, nor is what a member's
// provider falls back to, which a group doesn't follow (planGroup).
func piGroupLife(id, api string) piLife {
	g, ms, ok := provider.GroupFinder()(id)
	if !ok || len(ms) == 0 {
		return piLife{}
	}
	if (len(ms) > 1 || piSeveral(ms[0].Provider)) && piGoesRound(g.Routing, g.Affinity) {
		return piLife{}
	}
	short, claude, unknown := 0, false, false
	for _, m := range ms {
		if piMemberGoesRound(g, m) {
			return piLife{}
		}
		l := piLifeOf(m.Provider, m.Model, api, len(ms) == 1)
		switch {
		case l.costly:
			return piLife{costly: true}
		case l.short == 0:
			unknown = true
			continue
		case short == 0 || l.short < short:
			short = l.short
		}
		claude = claude || provider.ClaudeModel(m.Provider.OwnModelID(m.Model))
	}
	if unknown && !claude {
		return piLife{}
	}
	return piLife{short: short}
}

// piLifeOf is model's of p, asked on api:
//
//   - Claude, on Anthropic's Messages API: 5 minutes, or an hour asked with
//     a 1h cache_control, Pi's long
//     (https://platform.claude.com/docs/en/build-with-claude/prompt-caching).
//     Only where p takes Messages: a relay of Chat alone is sent the
//     request translated, without its cache_control.
//   - Claude asked on Chat or Responses that the gateway asks on Messages:
//     5 minutes, as it marks the translated request (addedMark).
//   - GPT, on OpenAI's Responses API: 5 to 10 minutes in memory
//     (https://developers.openai.com/api/docs/guides/prompt-caching). Only
//     some models offer the 24h retention, so no long.
//   - Kimi K3 and K3.1 Pro, on Moonshot's own API: 5 minutes on every API
//     unless the request asks an hour, which Pi doesn't
//     (https://platform.kimi.ai/docs/guide/context-caching and
//     https://platform.kimi.com/docs/guide/context-caching). An
//     organization's cache is its own there, so only where one key can
//     answer: with several, or beside a group's other members, a
//     conversation's first request isn't kept to where it went until it is
//     answered, and Pi replays one while it still streams.
//
// Every other vendor's is unknown: it publishes none, a range with no low
// end, or one for requests marked as Pi doesn't mark them. alone is whether
// nothing but p can answer: false beside a group's other members. A model
// the user lists by another id is judged by its vendor's.
//
// Another magpie tells its models' names and the providers they are under,
// not whose API those are: a Gemini or a DeepSeek there may have its small
// limits raised or not (thinksByDefault), so only a Claude and a GPT, whose
// replay doesn't hang on it, are known.
func piLifeOf(p provider.Provider, model, api string, alone bool) piLife {
	if piReplayCostly(p, model, api) {
		return piLife{costly: true}
	}
	name := piModelName(p.OwnModelID(model))
	switch {
	case strings.HasPrefix(name, "claude"):
		if api != "anthropic-messages" && piAskedOnMessages(p, model) {
			return piLife{short: 300}
		}
		if api == "anthropic-messages" && slices.Contains(p.Relayed(model), provider.Anthropic) {
			return piLife{short: 300, long: 3600}
		}
	case strings.HasPrefix(name, "gpt"):
		if api == "openai-responses" {
			return piLife{short: 300}
		}
	case p.IsRemoteMagpie():
		return piLife{costly: true}
	case slices.Contains(piKimiCached, name):
		if alone && !piSeveral(p) && slices.Contains(piKimiHosts, p.Host()) {
			return piLife{short: 300}
		}
	}
	return piLife{}
}

// piKimiCached are the Kimi models whose cache lifetime Moonshot publishes:
// K2 and kimi-k3.2-flash have none on that page. piKimiHosts are its own
// API's: a Kimi Code membership's endpoints publish none, and a relay's
// kimi-k3 may be served by anyone.
var (
	piKimiCached = []string{"kimi-k3", "kimi-k3.1-pro", "kimi-k3.1-pro-highspeed"}
	piKimiHosts  = []string{"api.moonshot.ai", "api.moonshot.cn"}
)

// piModelName is a model's own name, after any vendor prefix.
func piModelName(model string) string {
	return strings.ToLower(model[strings.LastIndex(model, "/")+1:])
}

// piAskedOnMessages is whether the gateway asks model on Anthropic's
// Messages API though the client asked on another.
func piAskedOnMessages(p provider.Provider, model string) bool {
	return p.OnMessages(model) || slices.Equal(p.Relayed(model), []provider.Protocol{provider.Anthropic})
}

// piSeveral is whether p has more than one key a request may go to, or
// signs in with accounts, of which it may have several.
func piSeveral(p provider.Provider) bool {
	return p.Account != nil || len(p.KeysOn()) > 1
}

// piGoesRound is whether keys, accounts or members routed so are asked in
// turn: the user's next message goes to another one, which hasn't cached
// the conversation, so what a replay keeps is never read, and the replay
// of a message goes on to the next one too (affineAt's "new-turn"). A
// conversation kept for its session stays where it is.
func piGoesRound(routing, affinity string) bool {
	switch affinity {
	case provider.AffinitySession, provider.AffinityStrict:
		return false
	case provider.AffinityTurn, provider.AffinityOff:
		return routing == provider.Rotate || routing == provider.Weighted
	}
	return routing == provider.Rotate
}

// piMemberGoesRound is whether what is behind the member m of g is asked in
// turn: a group in g, or the keys of m's provider, by a routing of its own.
// Only the group asked says where a conversation stays, so on Auto it stays
// with who cached it, however that one was picked; free to move at each turn
// (or never kept), it goes where the one in turn leads, and so does its
// replay.
func piMemberGoesRound(g provider.Group, m provider.Member) bool {
	if g.Affinity != provider.AffinityTurn && g.Affinity != provider.AffinityOff {
		return false
	}
	return slices.ContainsFunc(m.Via, func(in provider.Group) bool { return piGoesRound(in.Routing, g.Affinity) }) ||
		m.Account == "" && piSeveral(m.Provider) && piGoesRound(m.Provider.Routing, g.Affinity)
}

// piFallsToCostly is whether a request p can't take goes on to a model whose
// replay is costly, by p's own fallbacks or every provider's: while p is out
// of its allowance each replay is a turn there. One merely of an unknown
// lifetime is asked for one token.
func piFallsToCostly(p provider.Provider, api string) bool {
	if len(provider.Fallbacks(p)) == 0 {
		return false
	}
	// once for all of p's models, while the files stay the same
	return provider.Kept("pi fallbacks "+api+" "+p.ID, func() bool {
		return slices.ContainsFunc(provider.FallbackModels(p), func(m provider.Member) bool {
			return piLifeOf(m.Provider, m.Model, api, false).costly
		})
	})
}

// piUncapped are the providers, by a subscription's or a plugin's id, that
// don't send their vendor the reply limit a request names, so Pi's replay
// runs a whole turn: a Claude subscription runs through Claude Code, which
// takes no limit; a ChatGPT sign-in's backend refuses it
// (provider.DropsOutputCap); each plugin builds its vendor's request
// without it (every plugin of magpie-community/plugins was read, at
// 0029bb2d7; the others keep the limit). agy-cli also keeps a live ACP/MCP
// turn, which a replay abandons while its tools run (#7164, iamhucong).
var piUncapped = map[string]bool{
	"claude": true, "codex": true, provider.ChatGPTAPIID: true,
	agyCLI: true, agyTUI: true, "catpaw": true, "comate": true, "cursor": true, "gemini-web": true,
	"google-ai-plan": true, "joycode": true, "kiro": true, "tabbit": true, "v0": true, "warp": true,
}

// piReplayCostly is whether Pi's replay of a request to model runs a whole
// turn, or reads nothing from the cache. Pi repeats the last request asked
// for one token 270 s into one that runs long, and every 270 s after it
// while the cache is worth keeping (pi-ai's cache-warming.js): on a
// ChatGPT sign-in each ran the turn again beside the one still streaming,
// a second reply in the session at 12:19:24 to the one asked at 12:14:54
// (我只会玩单机 on Discord, pi on codex/gpt-6.2-astra). One that can't be
// told is taken for costly: a model that isn't warmed costs a cache written
// again after a pause, one warmed wrongly a turn every 270 s.
func piReplayCostly(p provider.Provider, model, api string) bool {
	own := p.OwnModelID(model) // what the vendor is asked for
	claude := provider.ClaudeModel(own)
	uncapped := func(id string) bool {
		// Antigravity's own requests keep the limit for a Claude alone
		return piUncapped[id] || id == "antigravity" && !claude
	}
	switch {
	case p.DropsOutputCap(), p.Account != nil && p.Account.Agent == "claude":
		return true
	case p.IsPlugin():
		// by the plugin's own id, whatever magpie names its provider: a
		// provider of the user's named agy-cli is not it. What one of
		// somebody else's sends its vendor nobody here has read
		if uncapped(p.PluginProvider()) || !p.OfficialPlugin() {
			return true
		}
	case p.IsRemoteMagpie():
		// by the providers it is under there (#10396, xiangsam: agy-cli's
		// on another magpie, 89 of 178 replays read nothing from the
		// cache). Of a routing group there it tells the members' providers
		// at most, not their models or how it routes them
		path, ok := provider.RemotePath(p, own)
		if !ok {
			return true
		}
		for id := range strings.SplitSeq(path, "/") {
			if uncapped(strings.TrimSuffix(id, "-plugin")) {
				return true
			}
		}
	}
	// the gateway raises a small limit for a model that thinks unasked, by
	// the id it is listed by
	if gateway.ThinksByDefault(p, model) {
		return true
	}
	// a Claude that thinks on a budget, translated: one token leaves no
	// room for the budget, so the replay goes without thinking, and
	// Anthropic keeps the messages' cache apart for that. The translation
	// goes by the listed id: one named daily has a budget
	adaptive := gateway.AdaptiveThinking(model) && gateway.AdaptiveThinking(own)
	return claude && api != "anthropic-messages" && !adaptive && piAskedOnMessages(p, model)
}
