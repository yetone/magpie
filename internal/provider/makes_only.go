package provider

import (
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/catalog"
)

// MakesOnly is what p's model makes when it makes images or videos and
// answers no chat: KindImage or KindVideo, "" for a model that chats.
// outputs are the kinds of output its source lists (Entry.Outputs), nil
// when p serves it as no chat entry.
//
// A routing group's chat requests never go to such a member (membersFound
// with no media route's also): a group is a list to fall back on, and a
// conversation handed on to Hy-Image-3.5-preview or seedance-2-5 after its
// chat model failed (Sun QAQ on Discord) was sent as a chat to models made
// for the images and videos APIs. The image and video routes still draw
// and film on them (FindDrawingGroup, FindGroupAlso), and the Routing page
// says it of the member from this same answer (gui's memberJSON.Makes).
//
// What says so, first to last: the kind the user gave the model (#1399);
// a list that gives images or video and no text; a name only an image or
// video model has (catalog.ImagesAPI's images-API families, OpenAI's
// Sora, Seedance), which a list marking every output text doesn't
// outweigh; and for a model p serves as no chat entry, its row in p's
// fetched list (a model that films, or draws and lists no text).
func MakesOnly(p Provider, model string, outputs []string) string {
	switch k := p.ModelKind(model); k {
	case KindImage, KindVideo:
		return k
	case KindSpeech, KindTranscription:
		// said to serve an audio API: what it makes is the user's word,
		// not its list's or name's (ServesOnly says whether a group's
		// chats go to it)
		return ""
	}
	if !slices.Contains(outputs, "text") {
		switch {
		case slices.Contains(outputs, "video"):
			return KindVideo
		case slices.Contains(outputs, "image"):
			return KindImage
		}
	}
	if filmsByName(model) {
		return KindVideo
	}
	if catalog.ImagesAPI(model) {
		return KindImage
	}
	if outputs != nil {
		return ""
	}
	all, _ := catalog.LiveAll(p.ID) // shared: only read
	for _, m := range all {
		if m.ID != model {
			continue
		}
		switch {
		case m.Films:
			return KindVideo
		case m.Draws && !slices.Contains(m.OutputModalities, "text"):
			// catalog.Chat leaves it out of p's chats too; one that says
			// it gives text as well (Gemini's) is asked in chat still
			return KindImage
		}
	}
	return ""
}

// filmsByName is whether id names a family of video models only: OpenAI's
// Sora (catalog.FilmsID) and ByteDance's Seedance, which Ark makes at its
// content-generation tasks (the gateway's arkVideoModel) and a relay
// lists under the same name.
func filmsByName(id string) bool {
	if i := strings.LastIndexByte(id, '/'); i >= 0 {
		id = id[i+1:]
	}
	return catalog.FilmsID(id) || strings.Contains(strings.ToLower(id), "seedance")
}

// makesOnlyIn is MakesOnly with p's chat entry looked up in entries.
func makesOnlyIn(entries []Entry, find entryOf, p Provider, model string) string {
	var outputs []string
	if j := find(p.ID, model); j >= 0 {
		outputs = entries[j].Outputs
		if outputs == nil {
			outputs = []string{} // a chat entry: its row isn't read again
		}
	}
	return MakesOnly(p, model, outputs)
}

// ServesOnly is the API that is no chat p's model is made for
// (catalog.Serves*: embeddings, rerank, speech, transcriptions), "" for
// one that chats. listed is whether p lists it among its chat models.
//
// A routing group's chats never go to such a member either, for the
// reason MakesOnly gives: a group of a chat model, an embedding model and
// a text-to-speech one asked the last two to chat once the first failed,
// and a group of those alone was offered to agents as a model to talk
// with. Those APIs' own routes still ask them (FindGroupAlso).
//
// What says so: the user, who marked it a Speech or Transcription model,
// unless it is known to chat as well (chatsToo): gpt-audio and the Omni
// models do both, and are marked for the audio routes' sake; the API its
// row in p's fetched list is of, or p's preset or plugin names it for;
// and its id (catalog.ServesOf). A model listed among p's chats is taken
// for no chat only where its id says embeddings or rerank, which no chat
// model's does: a "-tts" or "transcribe" one may answer in chat too. Another
// magpie says its models' kinds itself, and an id of its may be a group's
// name (#10826): only its row is read. The Routing page says it of the
// member from this same answer (gui's memberJSON.Serves).
func ServesOnly(p Provider, model string, listed bool) string {
	switch k := p.ModelKind(model); k {
	case KindSpeech, KindTranscription:
		if p.chatsToo(model) {
			return ""
		}
		return k
	case KindImage, KindVideo:
		return "" // MakesOnly's
	}
	named := ""
	if !p.IsRemoteMagpie() {
		named = p.servesOfKind("", model)
	}
	if listed {
		if named == catalog.ServesEmbedding || named == catalog.ServesRerank {
			return named
		}
		return ""
	}
	all, _ := catalog.LiveAll(p.ID) // shared: only read
	for i := range all {
		if all[i].ID == model && all[i].Serves != "" {
			return all[i].Serves
		}
	}
	for _, kind := range []string{catalog.ServesEmbedding, catalog.ServesRerank, catalog.ServesSpeech, catalog.ServesTranscription} {
		if slices.ContainsFunc(p.PlanRetrieval(kind), func(m catalog.Model) bool { return m.ID == model }) {
			return kind
		}
	}
	return named
}

// chatsToo is whether p's model, which the user marked a Speech or
// Transcription model, is known as one to talk with too: by models.dev
// (catalog.Chats), under the id p knows it by, or by p's own list, which
// says it takes text and answers in text beside the audio it hears or
// speaks. A list that gives every model text alone says nothing of it.
func (p *Provider) chatsToo(model string) bool {
	own := p.OwnModelID(model)
	if catalog.Chats(own) {
		return true
	}
	all, _ := catalog.LiveAll(p.ID) // shared: only read
	for i := range all {
		if m := &all[i]; m.ID == own {
			in, out := m.InputModalities, m.OutputModalities
			return m.Serves == "" && slices.Contains(in, "text") && slices.Contains(out, "text") &&
				(slices.Contains(in, "audio") || slices.Contains(out, "audio"))
		}
	}
	return false
}

// noChatIn is what p's model is for when no chat of a routing group's goes
// to it: what it makes (MakesOnly), or the API it serves (ServesOnly);
// "" for a model that chats.
func noChatIn(entries []Entry, find entryOf, p Provider, model string) string {
	if k := makesOnlyIn(entries, find, p, model); k != "" {
		return k
	}
	return ServesOnly(p, model, find(p.ID, model) >= 0)
}

// NoChatGroup is the group id names when it is there and has a model, yet
// none a chat goes to: kinds is what its members are for (noChatIn), each
// once, in its order. rest is whether another of its members isn't served
// now (unticked, gone from its provider's list), and pick whether the one
// picked decides it (Manual). A chat sent there is told so by the
// gateway, as an agent may be set to such a group still, which none is
// offered.
func NoChatGroup(id string) (g Group, kinds []string, rest, pick, ok bool) {
	g, ms, ok := FindGroup(id)
	if !ok || len(ms) > 0 {
		return Group{}, nil, false, false, false
	}
	_, ms, _ = FindGroupAlso(id, func(Provider, string) bool { return true })
	entries := providerEntries()
	find := heldFrom("entries by", entries, entriesBy)
	found := map[string]bool{}
	for _, m := range ms {
		found[m.ID], found[m.Provider.ID+"/"+m.Model] = true, true
		if k := noChatIn(entries, find, m.Provider, m.Model); k == "" {
			rest = true
		} else if !slices.Contains(kinds, k) {
			kinds = append(kinds, k)
		}
	}
	for _, m := range g.routes() {
		rest = rest || !found[m]
	}
	return g, kinds, rest, g.Routing == Manual, len(kinds) > 0
}
