package gateway

import (
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// mediaMembers is the routing group ref with its members ready now for
// an API that is no chat, kind's (catalog.Serves*, provider.KindVideo):
// embeddings, rerank, speech, transcriptions, videos and decisions.
//
// A group the user made: a provider's picks are of its chat models, and
// these models are in no chat list (a fetched list keeps them apart,
// catalog.Model's Serves, Draws and Films), so a member of a provider
// with picks was dropped as unpicked and a group of them was a 404
// (XYenon on Discord). Such a member is kept, as a drawing's image models
// are (FindDrawingGroup, jzw690 on X). A chat model the user unticked
// (#3911) is on its provider's list and still stays out.
//
// A group magpie finds (#5339): the providers that serve a model of kind
// under exactly the same id, asked for by the group's id
// ("group/auto-embedding:embed-1") or by the model's own on its API's
// route ("embed-1" on /v1/embeddings) when more than one provider serves
// it (provider.KindGroup). It is in no list of groups, so agents, keys
// and Routing never see it.
func mediaMembers(ref, kind string) (provider.Group, []provider.Member, bool) {
	if provider.IsGroupRef(ref) {
		if g, ms, ok := provider.KindGroup(kind, ref, servesKind(kind)); ok {
			return g, ms, true
		}
		return provider.FindGroupAlso(ref, keptByMediaGroup(kind))
	}
	if !bareRef(ref) {
		return provider.Group{}, nil, false
	}
	if g, ms, ok := provider.KindGroup(kind, ref, servesKind(kind)); ok && len(ms) > 1 {
		return g, ms, true
	}
	return provider.Group{}, nil, false
}

// mediaGroupKinds are the APIs that are no chat a routing group of the
// user's is served on by its id, besides the images API (GroupDraws):
// each one's route finds the group's members by mediaMembers.
var mediaGroupKinds = []string{provider.KindVideo, catalog.ServesEmbedding, catalog.ServesRerank, catalog.ServesSpeech, catalog.ServesTranscription}

// GroupMakesMedia is whether the routing group ref ("group/<id>") is
// served on an API that is no chat: it has a member that draws
// (GroupDraws), or one its provider serves on the videos, embeddings,
// rerank, speech or transcriptions API (mediaMembers, servesKind). A
// group of such members only is none agents are offered, so the
// catalog leaves it out, yet each of those routes holds a gateway key to
// it by its id (groupGiven): the Gateway page lists it for a key's
// models from this (ati121 on GitHub, #10926).
func GroupMakesMedia(ref string) bool {
	if !provider.IsGroupRef(ref) {
		return false
	}
	if GroupDraws(ref) {
		return true
	}
	for _, kind := range mediaGroupKinds {
		_, ms, ok := mediaMembers(ref, kind)
		if !ok {
			continue
		}
		serves := servesKind(kind)
		if slices.ContainsFunc(ms, func(m provider.Member) bool { return serves(m.Provider, m.Model) }) {
			return true
		}
	}
	return false
}

// MediaMember is the provider and model a routing group's member
// ("provider/model") is sent to on an API that is no chat, and which one
// serves it (mediaGroupKinds), by the rule that API's route finds the
// group's members by (servesKind). Such a model is in no chat list, so
// provider.ResolveRoute doesn't find it: the Routing page and `magpie
// groups` read an embedding model the group answers with as served by
// none (小八 on Discord).
func MediaMember(ref string) (p provider.Provider, model, kind string, ok bool) {
	pid, model, cut := strings.Cut(ref, "/")
	if !cut {
		return provider.Provider{}, "", "", false
	}
	found, err := provider.Find(pid)
	if err != nil || !found.On() {
		return provider.Provider{}, "", "", false
	}
	if kind = MediaKind(*found, model); kind == "" {
		return provider.Provider{}, "", "", false
	}
	return *found, model, kind, true
}

// MediaKind is the API that is no chat p serves model on, one of
// mediaGroupKinds; "" for none.
func MediaKind(p provider.Provider, model string) string {
	for _, kind := range mediaGroupKinds {
		if servesKind(kind)(p, model) {
			return kind
		}
	}
	return ""
}

// keptByMediaGroup is FindGroupAlso's test for a model beside its provider's
// chat picks. Select none has no media picks either, so its member is kept
// only when servesKind says that provider still serves the model's own API.
// A provider with chat picks keeps a media model the chat list leaves out,
// as before.
func keptByMediaGroup(kind string) func(p provider.Provider, model string) bool {
	serves := servesKind(kind)
	return func(p provider.Provider, model string) bool {
		if p.ServesNone() {
			return serves(p, model)
		}
		return offChatList(p, model)
	}
}

// bareRef is whether ref names no provider: "embed-1", or a vendor's id
// with a slash of its own ("BAAI/bge-m3") where no provider has the part
// before it as its id.
func bareRef(ref string) bool {
	pid, _, ok := strings.Cut(strings.TrimSpace(ref), "/")
	if !ok {
		return true
	}
	_, err := provider.Find(pid)
	return err != nil
}

// servesKind says whether a provider serves a model of kind's under that
// id: its fetched list says so (catalog.LiveServing; Videomakers for
// videos), its chat list has an id that says so (another magpie's list,
// which keeps them as it lists them), or, for embeddings and rerank, its
// preset names it (PlanRetrieval).
func servesKind(kind string) func(p provider.Provider, model string) bool {
	is := func(m catalog.Model, model string) bool { return m.ID == model }
	if kind == kindDecision {
		return servesDecision
	}
	if kind == provider.KindVideo {
		return func(p provider.Provider, model string) bool {
			return slices.ContainsFunc(Videomakers(p), func(m catalog.Model) bool { return is(m, model) })
		}
	}
	return func(p provider.Provider, model string) bool {
		// a model its plugin lists is an audio model as the plugin says
		// what it gives (provider.PluginServing, #8663): an audio-only
		// one whose id says nothing is a speech model, a chat model that
		// also speaks is not
		if kind == catalog.ServesSpeech || kind == catalog.ServesTranscription {
			if _, found := provider.PluginServing(p, model); found {
				return p.ServesOf(model) == kind
			}
		}
		if slices.ContainsFunc(catalog.LiveServing(p.ID, kind), func(m catalog.Model) bool { return is(m, model) }) {
			return true
		}
		if p.ServesOf(model) == kind && slices.ContainsFunc(provider.KeptListing(p).Available, func(m catalog.Model) bool { return is(m, model) }) {
			return true
		}
		if kind == catalog.ServesTranscription && !p.ListsOff() && p.TranscribesCodex() && p.OwnModelID(model) == provider.CodexTranscriber {
			return true
		}
		return slices.ContainsFunc(p.PlanRetrieval(kind), func(m catalog.Model) bool { return is(m, model) })
	}
}

// RetrievalModels are the embedding or rerank models, kind's, p serves
// on /v1/embeddings or /v1/rerank by their own ids: those its fetched
// list says are of that API (catalog.LiveServing), then those its preset
// names (PlanRetrieval), each id once. They need no pick: the routes take
// them as listed.
func RetrievalModels(p provider.Provider, kind string) []catalog.Model {
	ms := slices.Clone(catalog.LiveServing(p.ID, kind))
	for _, m := range p.PlanRetrieval(kind) {
		if !slices.ContainsFunc(ms, func(x catalog.Model) bool { return x.ID == m.ID }) {
			ms = append(ms, m)
		}
	}
	return ms
}

// retrievalKind is the kind of model an operation of serveRetrieval's is
// asked of.
func retrievalKind(operation string) string {
	switch operation {
	case "rerank":
		return catalog.ServesRerank
	case "speech":
		return catalog.ServesSpeech
	case "transcriptions", "translations":
		return catalog.ServesTranscription
	case "decisions":
		return kindDecision
	}
	return catalog.ServesEmbedding
}

// offChatList is whether p's list of models to chat with lacks model:
// one made for another API, which no pick can name.
func offChatList(p provider.Provider, model string) bool {
	return !slices.ContainsFunc(provider.KeptListing(p).Available, func(m catalog.Model) bool { return m.ID == model })
}

// mediaGroupFirst is the model ref names for an API that is no chat,
// kind's: a group's first member (mediaMembers), or the one provider that
// serves a bare id of that kind (provider.KindGroup). Such a group or
// model is none agents are offered, so Resolve, which reads their
// catalog, doesn't take it.
func mediaGroupFirst(ref, kind string) (provider.Provider, string, bool) {
	if !provider.IsGroupRef(ref) && !bareRef(ref) {
		return provider.Provider{}, "", false
	}
	if _, ms, ok := mediaMembers(ref, kind); ok && len(ms) > 0 {
		return ms[0].Provider, ms[0].Model, true
	}
	if provider.IsGroupRef(ref) {
		return provider.Provider{}, "", false
	}
	if _, ms, ok := provider.KindGroup(kind, ref, servesKind(kind)); ok {
		return ms[0].Provider, ms[0].Model, true
	}
	return provider.Provider{}, "", false
}
