package provider

// A group's member may be sent in its vendor's fast mode (Discord: "gpt-6.1
// sol · high · fast"): OpenAI's priority processing (service_tier
// "priority", Codex's Fast) on a ChatGPT account or an OpenAI key, Cursor's
// -fast model, Claude's fast mode (speed "fast") on an Anthropic key for
// the Opus models that have it. A member whose model has none is sent as
// it is.
//
// Group.Fast lists those members as Members spells them, kept apart from
// the member's id so that a version before it, which reads no "fast",
// still routes to the member, only not fast. Typed, it is a last part
// ":fast" after the effort, if any: "codex/gpt-6.1-sol:high:fast".

import (
	"fmt"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/lazyre"
)

// FastWord is the last part of a member typed to be sent fast.
const FastWord = "fast"

// MemberFast splits a member typed with ":fast" after it into the member
// and true: "a/m:high:fast" is a/m:high, fast, unless a has a model
// "m:high:fast" of its own.
func MemberFast(id string) (member string, fast bool) {
	return memberFastIn(nil, id)
}

func memberFastIn(entries []Entry, id string) (string, bool) {
	if base, acct := MemberAccount(id); acct != "" {
		// "a/m:high:fast#x": fast is said before the account, which is last
		m, fast := memberFastIn(entries, base)
		return WithMemberAccount(m, acct), fast
	}
	i := strings.LastIndex(id, ":")
	if i <= 0 || !strings.EqualFold(id[i+1:], FastWord) {
		return id, false
	}
	if !strings.HasPrefix(id, GroupPrefix) && isModel(entries, id) {
		return id, false
	}
	return id[:i], true
}

// IsFast reports whether the group sends its member id fast as its own
// speed (Fast), not by the group's Speed: see MemberSpeed for both.
func (g Group) IsFast(id string) bool {
	return slices.Contains(g.Fast, id)
}

// The group's Speed, and a member's tier (SetMemberTier): the vendor's
// fast mode, Ultrafast where an account offers it, and the usual speed
// whatever the group's Speed says.
const (
	SpeedFast     = "priority"
	SpeedUltra    = "ultrafast"
	SpeedStandard = "standard"
)

// CleanSpeed is a group's Speed as it is kept: SpeedFast, SpeedUltra or
// "" (as the agent asks), from those or the words a person types.
func CleanSpeed(s string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", SpeedStandard, "agent", "default", "none", "off":
		return "", nil
	case SpeedFast, FastWord:
		return SpeedFast, nil
	case SpeedUltra, "ultra":
		return SpeedUltra, nil
	}
	return "", fmt.Errorf("a group's speed is fast, ultrafast or standard (the agent's own), not %q", s)
}

// MemberSpeed is how the group sends its member id, model m as p serves
// it: at its own speed where the user gave it one (Fast and Ultra, or
// Standard: as the agent asks), else at the group's Speed where m has a
// fast mode magpie can ask for (CanFast), as a member with no effort of
// its own reasons as the group's effort says. The group's Ultrafast is
// asked only where an account offers it on m (UltraOn, as the member's
// own Ultrafast is offered), and fast where none does. ultra gives the
// models Codex's accounts offer Ultrafast on, asked for only then.
func (g Group) MemberSpeed(id string, p Provider, m string, ultra func() map[string]bool) (fast, ultrafast bool) {
	if g.IsFast(id) {
		return true, g.IsUltra(id)
	}
	if g.Speed == "" || slices.Contains(g.Standard, id) || IsGroupRef(id) || !CanFast(p, m) {
		return false, false
	}
	return true, g.Speed == SpeedUltra && UltraOn(p, m, ultra())
}

// CanFast reports whether model, as p serves it, has a fast mode magpie
// can ask for: a ChatGPT account's GPT models (Codex's Fast), Cursor's
// models with a -fast one, an OpenAI key's GPT and o-series models on its
// Responses API (priority processing), an Anthropic key's Opus models with
// fast mode, a Claude subscription's models Claude Code has fast mode on
// (ClaudeFast: the bridge starts its Claude Code with fastMode in its
// settings, k0255947 on X), and a plugin's models it says are served at
// priority. A cloud (Bedrock, Vertex) refuses the field, so none of its
// models is. A provider the user added by
// its address (AddedByAddress) is asked for priority on a GPT model it
// serves on an OpenAI API, when the user switches it fast themselves
// (#1615): it is sent service_tier "priority" there, as Codex's own Fast
// already is (#1234), and one that turns the field away is asked again
// without it and not sent it again (the gateway's optional fields).
//
// A model the user said serves Fast (FastOffered, #8107) has it too,
// whatever its vendor's list says.
//
// model is the id p lists it by, which may be one the user gave it
// (SetModelID); what the vendor offers is read by the vendor's own id
// (OwnModelID), so a model listed as "luna" is gpt-6-luna to Codex, and a
// routing group's member of that id can be set Fast.
func CanFast(p Provider, model string) bool {
	return FastOffered(p, model) || listedFast(p, model)
}

// FastCheck is CanFast with what it reads of a provider alone read once,
// for a list of its models: a provider the user added by its address had
// IsBedrock (a walk of every API's base for its host) asked four times
// for each model, and the user's Fast settings copied twice.
type FastCheck struct {
	// each is CanFast itself: a plugin, another magpie, a subscription
	each bool
	// offered are the user's models that serve Fast (FastOffered), nil
	// where the provider can't be said to
	offered map[string]bool
	// none: a cloud (Bedrock) offers no fast mode
	none bool
	// on OpenAI's own Responses API, on Anthropic's own API, added by its
	// address on an OpenAI API other than OpenAI's
	openAI, anthropic, byAddress bool
}

// FastCheckOf is a FastCheck of p, for its models' CanFast (Can).
func FastCheckOf(p Provider) FastCheck {
	if p.IsPlugin() || p.IsRemoteMagpie() || p.Account != nil {
		return FastCheck{each: true}
	}
	var c FastCheck
	if FastOfferable(p) {
		c.offered = heldSettings().ModelFastOffered
	}
	if p.IsBedrock() {
		c.none = true
		return c
	}
	c.openAI = HostOf(p.Responses) == "api.openai.com"
	c.anthropic = HostOf(p.Anthropic) == "api.anthropic.com"
	c.byAddress = p.AddedByAddress() && !c.openAI && (p.Responses != "" || p.Chat != "")
	return c
}

// Can is CanFast(p, model), p the provider c was made of.
func (c FastCheck) Can(p Provider, model string) bool {
	if c.each {
		return CanFast(p, model)
	}
	if model != "" && c.offered[p.ID+"/"+model] {
		return true
	}
	if c.none || !c.openAI && !c.anthropic && !c.byAddress {
		return false
	}
	own := p.OwnModelID(model)
	if c.openAI && openAIFast.MatchString(own) || c.anthropic && ClaudeFast(own) {
		return true
	}
	return c.byAddress && openAIFast.MatchString(modelSlug(own))
}

// FastExtra reports whether p's fast mode on model is a Claude account's:
// Claude Code's own, which Anthropic bills to the account's usage credits
// as extra usage, never its plan, and which is held while magpie spends
// none (ClaudeExtraHeld). The GUI says so wherever the model is switched
// fast (k0255947 on X).
func FastExtra(p Provider, model string) bool {
	return p.Account != nil && p.Account.Agent == "claude" && ClaudeFast(p.OwnModelID(model))
}

// listedFast is CanFast by what magpie knows of the vendor alone, asked by
// the id p lists the model by.
func listedFast(p Provider, model string) bool {
	// the vendor's id: what its rules and lists below name the model by
	// (pluginModel and RemoteTiers read either)
	own := p.OwnModelID(model)
	if p.IsPlugin() {
		pp, ok := PluginOf(p.ID)
		if !ok {
			return false
		}
		// a model the plugin says its vendor serves at the priority tier
		// (serviceTiers, #2514), on its Chat or Responses API, which the
		// gateway sends service_tier "priority" there (Lovest on Discord:
		// only Cursor's plugin could be picked fast)
		m, listed := pluginModel(pp, model)
		if listed && pluginTierOn(pp.ID, m, "priority") {
			return true
		}
		// Cursor's plugin runs a model as its fast variant when the chat
		// request says service_tier "priority". From 0.2.2 it lists a model
		// once per context size (claude-opus-5-5@300k) and says fast on
		// the ones Cursor has a fast variant of (#1360); 0.1.x listed the
		// fast one as a model of its own, -fast, as the built-in does
		if p.PluginProvider() != "cursor" {
			return false
		}
		if listed && m.Fast {
			return true
		}
		if strings.HasSuffix(own, "-fast") {
			return false
		}
		_, ok = pluginModel(pp, own+"-fast")
		return ok
	}
	if p.IsRemoteMagpie() {
		// another magpie's model it offers its own Codex Fast on (its
		// list's service_tiers, #1234): a pick sent fast here goes on to
		// it with service_tier "priority", which it sends its vendor as
		// its own Codex's turn would be (littlekk88 on Discord: the
		// picker had no Fast for a remote magpie's model)
		return slices.Contains(RemoteTiers(p, model), "priority")
	}
	if p.Account != nil {
		switch p.Account.Agent {
		case "claude":
			// Claude Code's own fast mode (its /fast, fastMode in its
			// settings), which Anthropic bills to the account's usage
			// credits, never its plan (code.claude.com/docs/en/fast-mode)
			return ClaudeFast(own)
		case "codex":
			return strings.HasPrefix(own, "gpt-")
		case ChatGPTAPIID:
			// OpenAI's API, where its list for the sign-in says so: the
			// same "priority" Codex's /fast asks for (#7493)
			return slices.Contains(siwcTiers(own), "priority")
		case "cursor":
			if strings.HasSuffix(own, "-fast") {
				return false
			}
			_, ok := CursorVariants(own + "-fast")
			return ok
		}
		return false
	}
	if p.IsBedrock() {
		return false
	}
	// on OpenAI's Responses API: a request translated for its Chat API is
	// told no tier (TestCursorPluginFast)
	if HostOf(p.Responses) == "api.openai.com" && openAIFast.MatchString(own) {
		return true
	}
	if HostOf(p.Anthropic) == "api.anthropic.com" && ClaudeFast(own) {
		return true
	}
	return OwnFast(p, model)
}

// RemoteTiers are the service tiers another magpie's list says it offers
// on model (#1234), nil for a provider that isn't one.
func RemoteTiers(p Provider, model string) []string {
	if !p.IsRemoteMagpie() {
		return nil
	}
	for _, m := range p.liveByID(model) {
		if len(m.Tiers) > 0 {
			return m.Tiers
		}
	}
	return nil
}

// OwnFast reports whether model has a fast mode only as the user's own
// provider may serve it (#1615): a GPT model on a provider they added by
// its address, on an OpenAI API, which magpie can't tell serves priority
// and asks for it all the same when the user switches it fast. Not where
// CanFast knows the vendor's (OpenAI's own API). A model the user said
// serves Fast (FastOffered) is asked for it so too, on a preset's
// provider as well, and on OpenAI's own API. model is the id p lists it
// by, as FastOffered keeps it; whether it is a GPT model is read by the
// provider's own id of it (OwnModelID).
func OwnFast(p Provider, model string) bool {
	if FastOffered(p, model) {
		return true
	}
	if !p.AddedByAddress() || p.IsBedrock() || HostOf(p.Responses) == "api.openai.com" {
		return false
	}
	return (p.Responses != "" || p.Chat != "") && openAIFast.MatchString(modelSlug(p.OwnModelID(model)))
}

// AddedByAddress reports whether the user added the provider by its
// address: no preset, no account, no plugin. The tier an agent asks for
// goes to it as it was asked (the gateway's OwnTier).
func (p *Provider) AddedByAddress() bool {
	return p.ID != "" && p.Preset == "" && p.Account == nil && !p.IsPlugin()
}

// modelSlug is a model's id as its own vendor names it, as a provider the
// user added may serve it: openai/GPT-6-sol is gpt-6-sol.
func modelSlug(model string) string {
	model = strings.ToLower(model)
	if i := strings.LastIndex(model, "/"); i >= 0 {
		model = model[i+1:]
	}
	return model
}

var (
	openAIFast = lazyre.New(`^(gpt-|o\d)`)
	// a dated id is its model's: claude-opus-4-8-20260501
	claudeDated = lazyre.New(`-\d{8}$`)
)

// claudeFastModels are the Claude models with fast mode (speed "fast",
// beta fast-mode-2026-02-01). Fable 5.2 has it from its launch
// (2026-11-09, $16/$80 per Mtok; Claude Code 2.1.321 offers it on Fable
// 5.2 and Mythos 5.2); Fable 5.1 and before never had it. Opus 4.8's
// was taken away on 2026-11-30: Anthropic's API turns a fast request
// for it away since (code.claude.com/docs/en/fast-mode), so it is sent
// at the usual speed. Opus 5.6 has none yet: Claude Code runs it at the
// usual speed when fast is asked.
var claudeFastModels = []string{"claude-opus-5", "claude-opus-5-5", "claude-fable-5-2"}

// openAIUltraModels are the models OpenAI's API serves at service_tier
// "ultrafast" (OoopsHh on X): GPT-6.2 Astra, GPT-6.2 Sol, GPT-6 Astra and
// GPT-6.1 Sol, as its Ultrafast mode guide names them
// (developers.openai.com/api/docs/guides/ultrafast-mode), on its Responses
// API alone: on 11-18 api.openai.com's /v1/responses took the tier for these
// four and turned it away ("Invalid service_tier argument") for GPT-6 Sol
// and GPT-6.1 Terra, and /v1/chat/completions turned it away for all.
var openAIUltraModels = []string{"gpt-6.2-astra", "gpt-6.2-sol", "gpt-6-astra", "gpt-6.1-sol"}

// OpenAIUltra reports whether OpenAI's API serves model, or a dated
// snapshot of it, at service_tier "ultrafast".
func OpenAIUltra(model string) bool {
	return slices.Contains(openAIUltraModels, catalog.TrimDated(modelSlug(model)))
}

// ClaudeFast reports whether a Claude model has fast mode.
func ClaudeFast(model string) bool {
	return slices.Contains(claudeFastModels, claudeDated.ReplaceAllString(strings.ToLower(model), ""))
}

// cleanFast takes a member typed with ":fast" as one the group sends fast,
// and keeps g.Fast to the group's own models as Members spells them, each
// once. A group in the group is sent as its own members say, so it takes
// none; a model with no fast mode is refused, as long as it is served.
func cleanFast(entries []Entry, g *Group) error {
	for i, m := range g.Members {
		if id, fast := memberFastIn(entries, strings.TrimSpace(m)); fast {
			g.Members[i] = id
			g.Fast = append(g.Fast, id)
		}
	}
	key := func(id string) string { return cleanMember(entries, strings.TrimSpace(id)) }
	var members []string
	for _, m := range g.Members {
		members = append(members, key(m))
	}
	var out []string
	for _, f := range g.Fast {
		f = key(f)
		if !slices.Contains(members, f) && !g.away(entries, f) || slices.Contains(out, f) {
			continue // taken out of the group
		}
		model, _ := memberEffortIn(entries, f)
		if IsGroupRef(model) {
			return fmt.Errorf("%s is a group: its models are sent as it says, so it takes no :%s", model, FastWord)
		}
		if p, m, ok := resolveIn(entries, model); ok && !CanFast(p, m) {
			return fmt.Errorf("%s has no fast mode magpie can ask for (ChatGPT and OpenAI GPT models, a GPT model on a provider you added by its address, Cursor's with a fast one, a plugin's it says are served at priority, another magpie's it offers Fast on, and Claude Opus 5 and 5.5 and Fable 5.2 on an Anthropic key or a Claude subscription have)", model)
		}
		out = append(out, f)
	}
	g.Fast = out
	// Ultra is a part of Fast: a member kept out of it is kept out here
	g.Ultra = slices.DeleteFunc(slices.Clone(g.Ultra), func(u string) bool { return !slices.Contains(out, key(u)) })
	var err error
	if g.Speed, err = CleanSpeed(g.Speed); err != nil {
		return err
	}
	// held at the usual speed: a model of the group's, once, that isn't
	// sent fast of its own. Kept while the group has no Speed, for when
	// it has one again
	var std []string
	for _, m := range g.Standard {
		m = key(m)
		if model, _ := memberEffortIn(entries, m); IsGroupRef(model) || !slices.Contains(members, m) && !g.away(entries, m) || slices.Contains(out, m) || slices.Contains(std, m) {
			continue
		}
		std = append(std, m)
	}
	g.Standard = std
	return nil
}

// IsUltra reports whether the group sends member id in the faster mode.
func (g Group) IsUltra(id string) bool {
	return slices.Contains(g.Ultra, id) && slices.Contains(g.Fast, id)
}

// SetMemberFast sends the group's member id fast, or not, where it is in
// the group.
func (g *Group) SetMemberFast(id string, fast bool) {
	tier := ""
	if fast {
		tier = "priority"
	}
	g.SetMemberTier(id, tier)
}

// SetMemberTier sends the group's member id at tier: "" as the group's
// Speed says (the usual speed while it has none), "priority" fast,
// "ultrafast" the faster mode of an account that offers it, SpeedStandard
// the usual speed whatever the group's Speed says. Only a member that is
// in the group is set.
func (g *Group) SetMemberTier(id, tier string) {
	not := func(x string) bool { return x == id }
	g.Fast = slices.DeleteFunc(slices.Clone(g.Fast), not)
	g.Ultra = slices.DeleteFunc(slices.Clone(g.Ultra), not)
	g.Standard = slices.DeleteFunc(slices.Clone(g.Standard), not)
	if tier == "" || !slices.Contains(g.Members, id) {
		return
	}
	if tier == SpeedStandard {
		g.Standard = append(g.Standard, id)
		return
	}
	g.Fast = append(g.Fast, id)
	if tier == "ultrafast" {
		g.Ultra = append(g.Ultra, id)
	}
}

// RenameMember has the group's member from go by to (its effort changed):
// its rules, its pick, its speed, its being off and its weight follow
// it.
func (g *Group) RenameMember(from, to string) {
	for i, m := range g.Members {
		if m == from {
			g.Members[i] = to
		}
	}
	for i := range g.Rules {
		g.Rules[i].MapUses(func(u string) string {
			if u == from {
				return to
			}
			return u
		})
	}
	if g.Pick == from {
		g.Pick = to
	}
	if g.Review == from {
		g.Review = to
	}
	for i, f := range g.Fast {
		if f == from {
			g.Fast[i] = to
		}
	}
	for i, f := range g.Ultra {
		if f == from {
			g.Ultra[i] = to
		}
	}
	for i, f := range g.Standard {
		if f == from {
			g.Standard[i] = to
		}
	}
	for i, p := range g.Placed {
		if p == from {
			g.Placed[i] = to
		}
	}
	for i, o := range g.Off {
		if o == from {
			g.Off[i] = to
		}
	}
	for i, o := range g.RuleOnly {
		if o == from {
			g.RuleOnly[i] = to
		}
	}
	g.renameWeights(func(m string) string {
		if m == from {
			return to
		}
		return m
	})
	g.Caps = renamedWeights(g.Caps, func(m string) string {
		if m == from {
			return to
		}
		return m
	})
	g.EffortMaps = renamedEffortMaps(g.EffortMaps, func(m string) string {
		if m == from {
			return to
		}
		return m
	})
	g.GroupEfforts = renamedGroupEfforts(g.GroupEfforts, func(m string) string {
		if m == from {
			return to
		}
		return m
	})
}
