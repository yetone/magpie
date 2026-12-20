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
		// not its list's or name's, and a group's chats go to it as before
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
