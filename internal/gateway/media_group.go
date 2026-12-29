package gateway

import (
	"cmp"
	"slices"
	"strings"
	"sync"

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
	if gid, ok := provider.GroupFor(ref); ok {
		if g, ms, ok := provider.FindGroupAlso(gid, keptByMediaGroup(kind)); ok && !g.Auto && len(ms) > 0 {
			serves := servesKind(kind)
			var matched []provider.Member
			for _, m := range ms {
				if serves(m.Provider, m.Model) || audioKind(m.Provider, m.Model) == kind {
					matched = append(matched, m)
				}
			}
			if len(matched) > 0 {
				return g, matched, true
			}
		}
	}
	if g, ms, ok := bareKindGroup(ref, kind); ok && len(ms) > 1 {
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
		if slices.ContainsFunc(ms, func(m provider.Member) bool {
			return serves(m.Provider, m.Model) || audioKind(m.Provider, m.Model) == kind
		}) {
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
	return audioKind(p, model)
}

// audioKind is the audio API model is listed for among p's speech and
// transcription models (AudioModels), "" when it is none of them.
// servesKind goes by the ids p's own list has, so it doesn't know one the
// user typed in or lists by an id of their own, which the route asks all
// the same: a group's row said no provider serves it.
func audioKind(p provider.Provider, model string) string {
	return provider.Kept("audio kinds "+p.ID, func() map[string]string {
		out := map[string]string{}
		if p.ServesNone() {
			return out
		}
		for _, m := range p.AudioModels() {
			out[m.ID] = m.Serves
		}
		return out
	})[model]
}

// MediaModel is a model an API that is no chat serves, as the lists a
// routing group's members are picked from know it (MediaModels).
type MediaModel struct {
	ID           string // "provider/model"
	Provider     string // its provider's id
	ProviderName string
	Name         string
	Kind         string // provider.KindImage, or one of mediaGroupKinds
	Released     string // as catalog.Model's, "" when nothing says
	// Unticked: the user unticked it in its provider's editor. It is
	// offered nowhere, and still serves when named.
	Unticked bool
	// Disabled: it is off in Settings › Models › Disabled models, so every
	// route refuses it (modelOff).
	Disabled bool
}

// Offered is whether a list to pick from has m: neither unticked nor
// disabled.
func (m MediaModel) Offered() bool { return !m.Unticked && !m.Disabled }

// MediaModels are the models a routing group can have besides those of a
// chat list: every image, video, embedding, rerank, speech and
// transcription model the providers switched on serve, read as their own
// APIs and /v1/models read them (Drawers, Videomakers, servedModels). A
// model of two kinds is there once, as the first of them in the order a
// member's kind is told by (MediaKind), and is unticked when it is in both.
// An embedding model no key of its provider can be asked for is left out
// (EmbeddingListed).
//
// The Routing page's Add a model had the image models of these alone, and
// `magpie group` and the terminal's Routing none, so a group of speech or
// embedding models could only be typed into groups.json (cheez_ai on X).
//
// Kept with the catalog, as the Routing page is asked for on every poll
// (provider.Kept): shared, only for reading.
func MediaModels() []MediaModel {
	return provider.Kept("media models", readMediaModels)
}

func readMediaModels() []MediaModel {
	var out []MediaModel
	unknown, disabled := provider.DisabledUnknown(), provider.DisabledPattern()
	for _, p := range provider.All() {
		if !p.On() || p.DecideOnly() {
			continue
		}
		avail := func() []catalog.Model { return provider.KeptListing(p).Available }
		audio := sync.OnceValue(func() []catalog.Model {
			if p.ListsOff() {
				return p.AudioModelsWithAvailable(nil)
			}
			return p.AudioModelsWithAvailable(avail())
		})
		at := map[string]int{} // each model's place in out
		add := func(kind string, ms []catalog.Model, unticked func(string) bool) {
			for _, m := range ms {
				if i, ok := at[m.ID]; ok {
					out[i].Unticked = out[i].Unticked && unticked(m.ID)
					continue
				}
				at[m.ID] = len(out)
				out = append(out, MediaModel{
					ID: p.ID + "/" + m.ID, Provider: p.ID, ProviderName: p.Name, Name: cmp.Or(m.Name, m.ID), Kind: kind,
					Released: cmp.Or(m.Released, catalog.ReleasedOf(m.ID)),
					Unticked: unticked(m.ID), Disabled: unknown || disabled(p.ID, m.ID) != "",
				})
			}
		}
		add(provider.KindImage, DrawersOf(p, avail), p.DrawerHidden)
		for _, kind := range mediaGroupKinds {
			switch kind {
			case provider.KindVideo:
				add(kind, VideomakersOf(p, avail), p.VideomakerHidden)
			case catalog.ServesEmbedding:
				can := EmbeddingListed(p)
				add(kind, slices.DeleteFunc(servedModelsOf(p, kind, audio), func(m catalog.Model) bool { return !can(m.ID) }), p.APIModelHidden)
			default:
				add(kind, servedModelsOf(p, kind, audio), p.APIModelHidden)
			}
		}
	}
	return out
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
// plugin lists it (PluginRetrievalModels) or its preset names it
// (PlanRetrieval).
func servesKind(kind string) func(p provider.Provider, model string) bool {
	is := func(m catalog.Model, model string) bool { return m.ID == model }
	if kind == KindDecision {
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
		// an embedding or rerank model only its plugin's own list has,
		// where the chat list leaves it out (#10417)
		if slices.ContainsFunc(p.PluginRetrievalModels(kind), func(m catalog.Model) bool { return is(m, model) }) {
			return true
		}
		return slices.ContainsFunc(p.PlanRetrieval(kind), func(m catalog.Model) bool { return is(m, model) })
	}
}

// RetrievalModels are the embedding or rerank models, kind's, p serves
// on /v1/embeddings or /v1/rerank by their own ids: those its fetched
// list says are of that API (catalog.LiveServing), those its plugin
// lists (PluginRetrievalModels), then those its preset names
// (PlanRetrieval), each id once. They need no pick: the routes take
// them as listed.
func RetrievalModels(p provider.Provider, kind string) []catalog.Model {
	ms := slices.Clone(catalog.LiveServing(p.ID, kind))
	add := func(m catalog.Model) {
		if !slices.ContainsFunc(ms, func(x catalog.Model) bool { return x.ID == m.ID }) {
			ms = append(ms, m)
		}
	}
	// a plugin's chat list leaves out the models that serve only another
	// API (pluginTalks, #3279), so its own list is read here too (#10417)
	for _, m := range p.PluginRetrievalModels(kind) {
		add(m)
	}
	for _, m := range p.PlanRetrieval(kind) {
		add(m)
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
		return KindDecision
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
		serves := servesKind(kind)
		for _, m := range ms {
			if serves(m.Provider, m.Model) || audioKind(m.Provider, m.Model) == kind {
				return m.Provider, m.Model, true
			}
		}
		return ms[0].Provider, ms[0].Model, true
	}
	if provider.IsGroupRef(ref) {
		return provider.Provider{}, "", false
	}
	if _, ms, ok := bareKindGroup(ref, kind); ok {
		return ms[0].Provider, ms[0].Model, true
	}
	return provider.Provider{}, "", false
}

// The bands bareMediaRank puts a bare media model's candidates in. Those
// past the hidden one are kept so the refusal says why.
const (
	bareMediaRankOpen   = iota // listed, the model ticked and enabled
	bareMediaRankHidden        // the provider Unlisted, or the model unticked in its editor
	bareMediaRankOff           // the model disabled in Settings › Models: 403
	bareMediaRankBarred        // the provider kept from the agent asking (barredFor)
	bareMediaRankNone          // no candidate
)

// bareMediaRank orders the providers a bare media model id could mean;
// within a band they keep provider.All's order. hidden is whether model is
// unticked in p's editor.
func bareMediaRank(p provider.Provider, model string, hidden bool) int {
	if _, off := modelOff(p, model, p.ID+"/"+model); off {
		return bareMediaRankOff
	}
	if p.Unlisted || hidden {
		return bareMediaRankHidden
	}
	return bareMediaRankOpen
}

// videoRank is bareMediaRank of p's video model.
func videoRank(p provider.Provider, model string) int {
	return bareMediaRank(p, model, p.VideomakerHidden(model))
}

// retrievalRank is bareMediaRank of p's model of another API that is no
// chat, image or video: embeddings, rerank, audio.
func retrievalRank(p provider.Provider, model string) int {
	return bareMediaRank(p, model, p.APIModelHidden(model))
}

// bareKindGroup is provider.KindGroup for a model's bare name. A group of
// only unlisted or unticked providers gives way to an open one given the
// model by hand (resolvedAhead), but for a video: a model by hand is none
// magpie can film with, so there the group stays.
func bareKindGroup(ref, kind string) (provider.Group, []provider.Member, bool) {
	g, ms, ok := provider.KindGroup(kind, ref, servesKind(kind))
	if ok && len(ms) > 0 && kind != provider.KindVideo {
		if _, _, ahead := resolvedAhead(ref, retrievalRank(ms[0].Provider, ms[0].Model)); ahead {
			return provider.Group{}, nil, false
		}
	}
	return g, ms, ok
}

// resolvedAhead is the provider the bare id of such a model resolves to as
// a chat model does, when it ranks before best: an open provider given
// the model by hand, whose list doesn't name it, comes before an unlisted
// one whose list does.
func resolvedAhead(id string, best int) (provider.Provider, string, bool) {
	if best == bareMediaRankOpen {
		return provider.Provider{}, "", false
	}
	p, model, ok := provider.Resolve(id)
	if !ok || retrievalRank(p, model) >= best {
		return provider.Provider{}, "", false
	}
	return p, model, true
}
