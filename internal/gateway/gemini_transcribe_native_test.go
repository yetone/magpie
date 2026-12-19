package gateway

import (
	"bytes"
	"encoding/base64"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tidwall/gjson"
)

// oranguice's Interactions request (#10730) goes to Google's own
// Interactions as sent, transcription_config and all, with the model the
// bare id; it was a chat at /v1beta/openai/chat/completions that kept
// only the audio, and came back with no steps. Google's answer, its word
// timestamps in it, comes back as Google gave it. A streamed ask is
// turned away, as its answer is read whole.
func TestGeminiTranscribeInteractionsAsSent(t *testing.T) {
	s, seen := googleScribe(t, geminiTranscribed)
	wav := base64.StdEncoding.EncodeToString([]byte("RIFF....WAVE"))
	secret := "sk-ant-api03-" + strings.Repeat("Ab3x", 20)
	req := `{"model":"google/models/gemini-transcribe-1","store":false,"input":[{"type":"audio","mime_type":"audio/wav","data":"` + wav + `"}],` +
		`"system_instruction":"Spell ` + secret + ` as said",` +
		`"generation_config":{"transcription_config":{"mode":{"type":"verbatim","timestamp_granularities":["word"]}}}}`
	w := ixPost(t, s.Handler(), "", req)
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if n := len(gjson.Get(w.Body.String(), "steps.0.content.0.annotations").Array()); n != 6 {
		t.Fatalf("%d word_info: %s", n, w.Body)
	}
	asked := seen()
	if len(asked) != 1 || asked[0].url != "https://generativelanguage.googleapis.com/v1beta/interactions" || asked[0].key != "AIza-test" {
		t.Fatalf("asked %+v", asked)
	}
	b := asked[0].body
	if gjson.GetBytes(b, "model").String() != "gemini-transcribe-1" || gjson.GetBytes(b, "input.0.data").String() != wav ||
		gjson.GetBytes(b, "generation_config.transcription_config").Raw != `{"mode":{"type":"verbatim","timestamp_granularities":["word"]}}` || gjson.GetBytes(b, "store").Raw != "false" ||
		bytes.Contains(b, []byte(secret)) || !gjson.GetBytes(b, "system_instruction").Exists() {
		t.Fatalf("Google was sent %s", b)
	}
	w = ixPost(t, s.Handler(), "", strings.Replace(req, `"store":false`, `"store":false,"stream":true`, 1))
	if w.Code != 400 || !strings.Contains(w.Body.String(), "comes whole") || len(seen()) != 1 {
		t.Fatalf("stream: %d %s", w.Code, w.Body)
	}
	// a chat model is still a chat, served as before
	if geminiTranscribeAsked("google/models/gemini-2.5-flash") || !geminiTranscribeAsked("google/models/gemini-3.5-transcribe") {
		t.Fatal("geminiTranscribeAsked")
	}
}

// The same on generateContent, the third route oranguice tried: the body
// goes to Google's generateContent as sent, audioTranscriptionConfig in
// it, instead of a chat that answered with no parts.
func TestGeminiTranscribeGenerateContentAsSent(t *testing.T) {
	answer := `{"candidates":[{"content":{"parts":[{"text":"Hello there."}],"role":"model"},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":304,"candidatesTokenCount":28}}`
	s, seen := googleScribe(t, answer)
	req := `{"contents":[{"role":"user","parts":[{"inlineData":{"mimeType":"audio/wav","data":"UklGRg=="}}]}],"generationConfig":{"audioTranscriptionConfig":{"wordTimestamp":true,"mode":"VERBATIM"}}}`
	r := httptest.NewRequest("POST", "/v1beta/models/google/models/gemini-transcribe-1:generateContent", strings.NewReader(req))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	if w.Code != 200 || w.Body.String() != answer {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	asked := seen()
	if len(asked) != 1 || asked[0].url != "https://generativelanguage.googleapis.com/v1beta/models/gemini-transcribe-1:generateContent" || !bytes.Equal(asked[0].body, []byte(req)) {
		t.Fatalf("asked %+v", asked)
	}
	r = httptest.NewRequest("POST", "/v1beta/models/google/models/gemini-transcribe-1:streamGenerateContent?alt=sse", strings.NewReader(req))
	r.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	if w.Code != 400 || !strings.Contains(w.Body.String(), "not streamGenerateContent") || len(seen()) != 1 {
		t.Fatalf("stream: %d %s", w.Code, w.Body)
	}
}

// Vertex AI is told why it isn't asked, instead of a 404 from an
// /audio/transcriptions its OpenAI-compatible API has not.
