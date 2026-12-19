package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// geminiAsIs is a Gemini API request for a Gemini Transcribe model, on
// /v1beta/interactions or generateContent, sent to Google as the client
// wrote it: transcription_config (generation_config's, or
// generationConfig's audioTranscriptionConfig) and the audio are Google's
// own, and a chat translation drops them. Only the model is written, the
// provider's own id of it, on Interactions, where it is in the body. It is
// routed, limited, masked and recorded as /v1/audio/transcriptions is
// (serveRetrieval), and the answer comes back as Google gave it.
type geminiAsIs struct {
	body []byte
	// interactions: asked on /interactions, else on generateContent
	interactions bool
}

func (g *geminiAsIs) mask(ctx context.Context, w http.ResponseWriter) (http.ResponseWriter, func(), maskHits, string, error) {
	w, all, done, hits, err := redactedHits(ctx, w, g.body)
	g.body = all
	return w, done, hits, string(all), err
}

// forModel is never sent: nativeAt asks every provider, or says why not.
func (g *geminiAsIs) forModel(string) ([]byte, string, error) { return g.body, "application/json", nil }

func (g *geminiAsIs) answerType(string) string { return "application/json" }

func (g *geminiAsIs) nativeAt(p provider.Provider, model string) (*vendorAsk, string) {
	if why := geminiTranscribeRefusal(p, model); why != "" {
		return nil, why
	}
	base := geminiTranscribeBase(p, model)
	if base == "" {
		return nil, fmt.Sprintf("%s has no Gemini API magpie can ask %s on: ask /v1/audio/transcriptions", p.Name, model)
	}
	body, url := g.body, base+provider.GeminiPath(model, false)
	if g.interactions {
		var req map[string]json.RawMessage
		if err := json.Unmarshal(g.body, &req); err != nil {
			return nil, "the body isn't a JSON object"
		}
		req["model"], _ = json.Marshal(geminiBareID(model))
		body, _ = json.Marshal(req)
		url = base + "/interactions"
	}
	return &vendorAsk{url: url, body: body, proto: provider.Gemini, answer: func(_ context.Context, b []byte) ([]byte, string, int, int, error) {
		var u struct {
			Usage struct {
				In  int `json:"total_input_tokens"`
				Out int `json:"total_output_tokens"`
			} `json:"usage"`
			Meta struct {
				In  int `json:"promptTokenCount"`
				Out int `json:"candidatesTokenCount"`
			} `json:"usageMetadata"`
		}
		if err := json.Unmarshal(b, &u); err != nil {
			return nil, "", 0, 0, fmt.Errorf("the answer isn't Gemini's: %v", err)
		}
		return b, "application/json", u.Usage.In + u.Meta.In, u.Usage.Out + u.Meta.Out, nil
	}}, ""
}

// geminiTranscribeAsked is whether a Gemini API request for model is one
// for a Gemini Transcribe model, which geminiAsIs serves: a model a list
// of transcription models shows (resolveRetrievalModel).
func geminiTranscribeAsked(model string) bool {
	_, m, ok := resolveRetrievalModel(model, catalog.ServesTranscription)
	return ok && geminiTranscribes(m)
}

// serveGeminiTranscribe serves a Gemini Transcribe model asked on the
// Gemini API (Interactions, or generateContent) with its body as sent.
// Its answer comes whole, so a streamed ask is turned away.
func (s *Server) serveGeminiTranscribe(w http.ResponseWriter, r *http.Request, model string, body []byte, interactions, stream bool) {
	if stream {
		how := "ask generateContent, not streamGenerateContent"
		if interactions {
			how = "ask with stream false"
		}
		writeError(w, provider.Gemini, http.StatusBadRequest, geminiBareID(model)+"'s transcript comes whole through magpie: "+how)
		return
	}
	op := "transcriptions"
	s.serveRetrieval(w, r, "/audio/transcriptions", op, time.Now(), model, &geminiAsIs{body: body, interactions: interactions})
}
