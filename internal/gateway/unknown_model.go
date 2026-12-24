package gateway

import (
	"cmp"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// unknownModel is what a request for a model magpie doesn't know is told
// (MOMO on Discord: "Zen-Space-Bunny" got a 404 that said neither how a
// model is named nor which one was meant): the ids nearest to it, the
// ways a model can be named, then every id there is. what is "" for a
// chat, or what the model was for (" to draw with"). A group magpie found
// that is gone with its model is said so, with what to do (GoneAutoGroup).
//
// The ids are those r may be told of (toldOf): a gateway key held to some
// models hears of those alone, nearest ones too, and of none when it may
// use none (aiandcloud on X: a key held to a routing group whose providers
// were all gone was told every provider and model magpie has).
func unknownModel(r *http.Request, asked, what string) string {
	es, held := toldOf(r)
	if provider.GoneAutoGroup(asked) {
		// a conversation saved on a group magpie found whose model no
		// provider serves now (canlee886 on X): what to do, not every id
		msg := fmt.Sprintf("magpie no longer serves %q%s: it was the routing group magpie found for a model, and no provider in magpie serves that model now", asked, what)
		if near := provider.ClosestIn(es, asked, 3); len(near) > 0 {
			msg += " (nearest now: " + strings.Join(near, ", ") + ")"
		}
		return msg + "; pick another model for this conversation in the agent (in Codex, the model menu under the message box), or add back a provider that serves it"
	}
	msg := fmt.Sprintf("magpie knows no model %q%s", asked, what)
	if near := provider.ClosestIn(es, asked, 3); len(near) > 0 {
		msg += "; did you mean " + strings.Join(near, ", ") + "?"
	}
	msg += " Name a model as provider/model (as /v1/models lists it), a routing group's id or name, or a bare model id" +
		" (one served by several providers goes to the group magpie found for it, else to the first of them in the Providers order)"
	ids := make([]string, 0, len(es))
	for _, e := range es {
		ids = append(ids, e.ID)
	}
	slices.Sort(ids)
	switch {
	case held && len(ids) > 0:
		msg += "; this gateway key may use " + strings.Join(ids, ", ")
	case held:
		msg += "; this gateway key may use none of magpie's models now"
	case len(ids) > 0:
		msg += "; it has " + strings.Join(ids, ", ")
	default:
		msg += "; add a provider in magpie first"
	}
	return msg
}

// retrievalWords name each API's models in unknownRetrieval.
var retrievalWords = map[string]string{
	catalog.ServesEmbedding:     "embedding",
	catalog.ServesRerank:        "rerank",
	catalog.ServesSpeech:        "text-to-speech",
	catalog.ServesTranscription: "transcription",
}

// noChatWords name what a routing group's member that holds no
// conversation is (provider.NoChatGroup).
func noChatWords(kind string) string {
	if w := retrievalWords[kind]; w != "" {
		return w
	}
	return kind // "image", "video"
}

// noChatGroupRefused is what a conversation or a token count asked of a
// routing group with no model that chats is told: which models it has
// instead, and what to do. No agent is offered such a group, but one may
// be set to it since before a member left it, and it isn't unknown.
func noChatGroupRefused(id string) (string, bool) {
	g, kinds, rest, pick, ok := provider.NoChatGroup(id)
	if !ok {
		return "", false
	}
	words := make([]string, len(kinds))
	for i, k := range kinds {
		words[i] = noChatWords(k)
	}
	what := words[len(words)-1]
	if n := len(words); n > 1 {
		what = strings.Join(words[:n-1], ", ") + " and " + what
	}
	if pick {
		return fmt.Sprintf("the routing group %s holds no conversation now: the model picked in it is for the %s API; pick a chat model in it on Magpie's Routing page, or another model in the agent", g.Name, what), true
	}
	also := ""
	if rest {
		also = ", and the others in it aren't served now"
	}
	return fmt.Sprintf("the routing group %s holds no conversation now: its %s models answer their own APIs, not a chat%s; add a chat model to it on Magpie's Routing page, or pick another model in the agent", g.Name, what, also), true
}

// unknownRetrieval is unknownModel for a model asked of kind's API on its
// route (/v1/embeddings, /v1/rerank, the audio routes): the nearest and
// every one of that API r may be told of (retrievalListed, as
// /v1/models?kind= lists them), not the chat models, which that route
// can't serve. An agent that kept a model picked before (Alma's Memory)
// was told "did you mean custom/qwen4-max?" for an embedding model, and
// nothing of the embedding models it could pick in its place (南京最清纯
// on Discord).
func unknownRetrieval(r *http.Request, asked, kind string) string {
	word, ok := retrievalWords[kind]
	if !ok || provider.GoneAutoGroup(asked) {
		return unknownModel(r, asked, "")
	}
	ls := retrievalListed(r, kind)
	_, held := keyListHolds(r)
	held = held || withGatewayKey(r) && provider.GroupsBound()
	es := make([]provider.Entry, len(ls))
	ids := make([]string, len(ls))
	for i := range ls {
		l := &ls[i]
		ids[i] = l.p.ID + "/" + l.m.ID
		es[i] = provider.Entry{ID: ids[i], Model: l.m.ID, Name: cmp.Or(l.m.Name, l.m.ID), Provider: &l.p}
	}
	msg := fmt.Sprintf("magpie knows no %s model %q", word, asked)
	if near := provider.ClosestIn(es, asked, 3); len(near) > 0 {
		msg += "; did you mean " + strings.Join(near, ", ") + "?"
	}
	switch {
	case held && len(ids) > 0:
		msg += " Pick one in its place in the agent's settings; this gateway key may use " + strings.Join(ids, ", ")
	case held:
		msg += "; this gateway key may use none of magpie's " + word + " models now"
	case len(ids) > 0:
		msg += fmt.Sprintf(" Pick one in its place in the agent's settings, as /v1/models?kind=%s lists them: %s", kind, strings.Join(ids, ", "))
	default:
		msg += fmt.Sprintf("; magpie serves no %s model now: add a provider that has one, or tick one under its %s models in the provider's editor", word, word)
	}
	return msg
}

// toldOf is the catalog r may be told of where it asked for something
// else: every entry, unless its gateway key is held to some models, or
// a routing group is bound to other keys than its (keyAllowed). Then it
// is what the key's lists show it, and held says so.
func toldOf(r *http.Request) ([]provider.Entry, bool) {
	_, held := keyListHolds(r)
	held = held || withGatewayKey(r) && provider.GroupsBound()
	return keyAllowed(r, provider.Catalog()), held
}

// toldOff is msg, the refusal of id, a model or group disabled in magpie
// (idOff, modelOff), when r may be told how id stands (nameTold); else
// what a model magpie knows nothing of is told, so the patterns and
// models disabled behind a group or a provider the gateway key wasn't
// given aren't read through it.
func toldOff(r *http.Request, id, msg string) string {
	if nameTold(r, id) {
		return msg
	}
	return unknownModel(r, id, "")
}

// nameTold says r may be told how id, the model or routing group it
// asked for, stands now (switched off, disabled, empty, a decision
// group): always, unless its gateway key is held to some models (then
// only of one the key's lists may name: a model of its, a group it names
// or may use) or a group is bound to other keys than its (groupBarred).
// Anything else is told as a model magpie knows nothing of for the key
// (unknownModel), so a key can't learn the user's providers, groups and
// models by asking for them (aiandcloud on X).
func nameTold(r *http.Request, id string) bool {
	who, held := keyListHolds(r)
	if !held && !withGatewayKey(r) {
		return true
	}
	if g, ok := namedGroup(id); ok {
		if withGatewayKey(r) && groupBarred(who, g) {
			return false
		}
		if !held {
			return true
		}
		_, ms, _ := provider.FindGroup(provider.GroupPrefix + g.ID)
		return groupNamed(who, g) || groupAllowed(who, g, ms) && len(ms) > 0
	}
	if !held {
		return true
	}
	model := strings.TrimSuffix(strings.TrimSpace(id), "[1m]")
	if p, m, ok := provider.Resolve(model); ok {
		return modelListed(who, p, m)
	}
	if p, ok := provider.SwitchedOff(model); ok {
		if pid, rest, ok := strings.Cut(model, "/"); ok && strings.EqualFold(pid, p.ID) {
			model = rest
		}
		return modelListed(who, p, model)
	}
	return false
}

// namedGroup is the routing group id names, by its ref, id or name: one
// served, switched off or with no member left.
func namedGroup(id string) (provider.Group, bool) {
	id = strings.TrimSuffix(strings.TrimSpace(id), "[1m]")
	gid, ok := provider.GroupIDOf(id)
	if !ok {
		ref, found := provider.GroupFor(id)
		if !found {
			return provider.Group{}, false
		}
		gid = strings.TrimPrefix(ref, provider.GroupPrefix)
	}
	if g, _, ok := provider.FindGroup(provider.GroupPrefix + gid); ok {
		return g, true
	}
	if g, ok := provider.DisabledGroup(provider.GroupPrefix + gid); ok {
		return g, true
	}
	for _, g := range provider.Groups() {
		if strings.EqualFold(g.ID, gid) {
			return g, true
		}
	}
	return provider.Group{}, false
}

// decideTold is nameTold for a System One request's model: a routing
// group or a model as nameTold judges it, or a decision model of a Jev
// provider the key's lists name ("provider/model"). RouteDecider's and
// decisionGroupOf's refusals name the user's groups, Jev providers and
// their models (switched off, ambiguous, "like jev/jev-latest"), so a key
// held to some models is told them only of what it may use; anything
// else is a model magpie knows nothing of, as on every other route.
func decideTold(r *http.Request, id string) bool {
	if nameTold(r, id) {
		return true
	}
	who, held := keyListHolds(r)
	if !held {
		return false
	}
	pid, rest, ok := strings.Cut(strings.TrimSpace(id), "/")
	if !ok || rest == "" {
		return false
	}
	for _, p := range provider.All() {
		if p.Decides() && strings.EqualFold(p.ID, pid) {
			return modelListed(who, p, rest)
		}
	}
	return false
}
