package gateway

import (
	"net/http"
	"slices"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// DeepTutor (v1.7.7 read) has a page for each kind of model it uses: chat,
// embedding, text to speech, speech to text, images, video. All of them
// ask the same GET /v1/models, with nothing in the request that says which
// page it is for, and each shows the rows that model_services
// (deeptutor/services/settings/provider_probe.py) reads as its kind, and
// those it can't read a kind from, marked unverified. Given magpie's chat
// models alone, its other pages had none to pick (anan_0615 on X). So a
// list DeepTutor asks for by its own key (agentOf) has these kinds too,
// each row marked with the field model_services reads:
//
//	output_modalities  "text" → chat, "embeddings" → embedding,
//	                   "audio" → text to speech, "image" → images
//	type               "transcription" → speech to text
//
// It reads neither magpie's kind nor modalities. Rerank and Decisions
// models have no page there, and are left out. So are video models: its
// adapters ask for a video at contents/generations/tasks (Ark's) or
// videos/generations (xAI's), and magpie serves OpenAI's /v1/videos alone,
// so one picked there would only fail.
//
// ?kind= still lists what it names, and ?format=text chat models alone.

// deepTutorLists is whether r is DeepTutor's own /v1/models, which is
// listed every kind it has a page for. One given another key (a gateway key
// the user typed in, the LAN's) can't be told from any Python client, and
// is listed as one.
func deepTutorLists(r *http.Request) bool {
	q := r.URL.Query()
	return agentOf(r) == "deeptutor" && !q.Has("kind") && q.Get("format") != "text"
}

// deepTutorChat marks m, e's row in a list of chat models, as DeepTutor
// reads one, when magpie knows that e chats. A model nothing says so of
// keeps no mark, and DeepTutor shows it on every page as unverified: a
// relay's list, which gives ids alone, may have named a speech model that
// magpie doesn't know for one.
func deepTutorChat(m map[string]any, e provider.Entry) {
	if chats(e) {
		m["output_modalities"] = []string{"text"}
	}
}

// chats is whether magpie knows that e answers a chat, not only that it
// has no reason to think otherwise: a routing group in the list (its
// members that only draw or film are never in a chat, membersFound), a
// model whose source says it writes text, or, when its source says nothing
// of what it writes, one with thinking levels or named for one that draws
// in a chat (gemini-*-image). The user's own word that it makes something
// else goes first.
func chats(e provider.Entry) bool {
	if e.Group != "" {
		return true
	}
	if e.Provider == nil || e.Provider.ModelKind(e.Model) != "" {
		return false
	}
	outputs := e.Outputs
	if outputs == nil {
		outputs = []string{} // a chat entry: its row isn't read again
	}
	if provider.MakesOnly(*e.Provider, e.Model, outputs) != "" {
		return false
	}
	if e.Outputs == nil {
		// MakesOnly has said that it doesn't draw on the images API alone
		return e.Thinks() || catalog.DrawsID(e.Model)
	}
	return slices.Contains(e.Outputs, "text")
}

// deepTutorRows is data, the rows of a list for DeepTutor, with each row
// of a kind other than chat marked as it reads it, and each id once:
// DeepTutor keeps one row an id, the last, so a Gemini model that both
// chats and draws, listed under each, would leave its chat page. The first
// row stays, marked with every kind the id was listed as.
func deepTutorRows(data []map[string]any) []map[string]any {
	at := make(map[any]int, len(data))
	out := data[:0]
	for _, m := range data {
		switch m["kind"] {
		case catalog.ServesEmbedding:
			m["output_modalities"] = []string{"embeddings"}
		case catalog.ServesSpeech:
			m["output_modalities"] = []string{"audio"}
		case catalog.ServesTranscription:
			m["type"] = "transcription"
		}
		i, listed := at[m["id"]]
		if !listed {
			at[m["id"]] = len(out)
			out = append(out, m)
			continue
		}
		first := out[i]
		if m["type"] == "transcription" {
			first["type"] = "transcription"
		}
		made, _ := first["output_modalities"].([]string)
		more, _ := m["output_modalities"].([]string)
		for _, k := range more {
			if !slices.Contains(made, k) {
				made = append(slices.Clip(made), k)
			}
		}
		if len(made) > 0 {
			first["output_modalities"] = made
		}
	}
	return out
}
