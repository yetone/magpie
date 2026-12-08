package gateway

import (
	"bytes"
	"cmp"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// openAIServing is a vendor with OpenAI's model list, as api.openai.com
// answers it (ids with object, created and owned_by, nothing more), and
// its speech, transcription, embeddings and rerank APIs. What each API
// was sent is kept by its path.
type openAIServing struct {
	mu   sync.Mutex
	sent map[string][]byte
	ct   map[string]string
}

func (u *openAIServing) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	if r.Header.Get("Authorization") != "Bearer key" {
		w.WriteHeader(401)
		return
	}
	u.mu.Lock()
	u.sent[r.URL.Path], u.ct[r.URL.Path] = body, r.Header.Get("Content-Type")
	u.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	switch r.URL.Path {
	case "/v1/models":
		io.WriteString(w, `{"object":"list","data":[`+
			`{"id":"gpt-4.1","object":"model","created":1744316542,"owned_by":"system"},`+
			`{"id":"tts-1","object":"model","created":1681940951,"owned_by":"openai-internal"},`+
			`{"id":"gpt-4o-mini-tts","object":"model","created":1742403959,"owned_by":"system"},`+
			`{"id":"whisper-1","object":"model","created":1677532384,"owned_by":"openai-internal"},`+
			`{"id":"gpt-4o-transcribe","object":"model","created":1742068463,"owned_by":"system"},`+
			`{"id":"text-embedding-3-small","object":"model","created":1705948997,"owned_by":"system"},`+
			`{"id":"bge-reranker-v2-m3","object":"model","created":1705948997,"owned_by":"system"}]}`)
	case "/v1/audio/speech":
		w.Header().Set("Content-Type", "audio/mpeg")
		w.Write(mp3)
	case "/v1/audio/transcriptions":
		io.WriteString(w, `{"text":"hello from the other computer"}`)
	case "/v1/embeddings":
		io.WriteString(w, `{"object":"list","model":"text-embedding-3-small","data":[{"object":"embedding","index":0,"embedding":[0.25,-0.5]}],"usage":{"prompt_tokens":3,"total_tokens":3}}`)
	case "/v1/rerank":
		io.WriteString(w, `{"model":"bge-reranker-v2-m3","results":[{"index":1,"relevance_score":0.9},{"index":0,"relevance_score":0.1}],"usage":{"total_tokens":12}}`)
	default:
		w.WriteHeader(404)
	}
}

func (u *openAIServing) got(path string) ([]byte, string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.sent[path], u.ct[path]
}

// Hank on Discord: with another computer's magpie as a provider, its
// image and video models came across, its TTS and ASR models didn't. A
// Remote magpie now has the other magpie's speech, transcription,
// embedding and rerank models: in Settings › Models › Speech's lists
// (ServingAll) and their routes' lists, never among the models agents
// chat with, and a request for one goes to that API of the other
// magpie's, which asks its vendor with the vendor's own id.
func TestRemoteMagpieServesItsAudioAndRetrievalModels(t *testing.T) {
	fresh(t)
	up := &openAIServing{sent: map[string][]byte{}, ct: map[string]string{}}
	vendor := httptest.NewServer(up)
	t.Cleanup(vendor.Close)
	// the other computer's provider
	saveFetched(t, provider.Provider{ID: "oa", Name: "OpenAI", Chat: vendor.URL + "/v1", Key: "key"})
	remote := httptest.NewServer(New().Handler())
	t.Cleanup(remote.Close)
	office := saveFetched(t, provider.Provider{ID: "office", Name: "Office", Preset: provider.RemoteMagpiePreset, Chat: remote.URL, Key: "remote-key"})

	for _, c := range []struct{ kind, ref string }{
		{catalog.ServesSpeech, "office/oa/tts-1"},
		{catalog.ServesSpeech, "office/oa/gpt-4o-mini-tts"},
		{catalog.ServesTranscription, "office/oa/whisper-1"},
		{catalog.ServesTranscription, "office/oa/gpt-4o-transcribe"},
	} {
		if all := ServingAll(c.kind); !slices.Contains(all, c.ref) {
			t.Errorf("Settings › Models › Speech's %s models have no %s: %v", c.kind, c.ref, all)
		}
	}
	audio := map[string]string{}
	for _, m := range office.AudioModels() {
		audio[m.ID] = m.Serves
	}
	if audio["oa/tts-1"] != catalog.ServesSpeech || audio["oa/whisper-1"] != catalog.ServesTranscription {
		t.Errorf("the Remote magpie's audio models: %v", audio)
	}
	for _, c := range []struct{ kind, id string }{
		{catalog.ServesEmbedding, "oa/text-embedding-3-small"},
		{catalog.ServesRerank, "oa/bge-reranker-v2-m3"},
	} {
		if ms := RetrievalModels(office, c.kind); !slices.ContainsFunc(ms, func(m catalog.Model) bool { return m.ID == c.id }) {
			t.Errorf("the Remote magpie's %s models have no %s: %+v", c.kind, c.id, ms)
		}
	}
	// none of them is a model to chat with, here either
	for _, e := range provider.Catalog() {
		if e.Provider.ID == "office" && catalog.ServesOf(e.Model) != "" {
			t.Errorf("offered to agents to chat with: %s", e.ID)
		}
	}

	s := New()
	code, h, got := postSpeech(t, s, "/v1/audio/speech", `{"model":"office/oa/tts-1","input":"Hello from the magpie.","voice":"coral"}`)
	if code != 200 || !bytes.Equal(got, mp3) || h.Get("Content-Type") != "audio/mpeg" {
		t.Fatalf("speech through the other magpie: %d %q %.200s", code, h.Get("Content-Type"), got)
	}
	var sent map[string]any
	b, _ := up.got("/v1/audio/speech")
	json.Unmarshal(b, &sent)
	if sent["model"] != "tts-1" || sent["input"] != "Hello from the magpie." || sent["voice"] != "coral" {
		t.Errorf("the vendor was asked to speak %s", b)
	}

	form, ctype := audioFormBody(t, "model", "office/oa/whisper-1")
	code, _, raw := postAudio(t, s, "/v1/audio/transcriptions", ctype, form)
	if code != 200 || !strings.Contains(raw, "hello from the other computer") {
		t.Fatalf("transcription through the other magpie: %d %s", code, raw)
	}
	b, ct := up.got("/v1/audio/transcriptions")
	if vals, audio := formOf(t, ct, b); vals["model"] != "whisper-1" || !bytes.Equal(audio, voice) {
		t.Errorf("the vendor was asked to transcribe %v (%d bytes of audio)", vals, len(audio))
	}

	code, _, raw2, _ := request(t, s, "POST", "/v1/embeddings", "application/json", `{"model":"office/oa/text-embedding-3-small","input":"a kite"}`)
	if b, _ := up.got("/v1/embeddings"); code != 200 || !bytes.Contains(b, []byte(`"model":"text-embedding-3-small"`)) {
		t.Errorf("embeddings through the other magpie: %d %s; the vendor was sent %s", code, raw2, b)
	}
	code, _, raw2, _ = request(t, s, "POST", "/v1/rerank", "application/json", `{"model":"office/oa/bge-reranker-v2-m3","query":"kite","documents":["a","b"]}`)
	if b, _ := up.got("/v1/rerank"); code != 200 || !bytes.Contains(b, []byte(`"model":"bge-reranker-v2-m3"`)) {
		t.Errorf("rerank through the other magpie: %d %s; the vendor was sent %s", code, raw2, b)
	}
}

// /v1/models lists the speech and transcription models a client asks for
// (?kind=speech,transcription, or all), each marked by its API, and none
// of them in the chat list it gives by default.
func TestModelsListSpeechAndTranscriptionKinds(t *testing.T) {
	fresh(t)
	up := &openAIServing{sent: map[string][]byte{}, ct: map[string]string{}}
	vendor := httptest.NewServer(up)
	t.Cleanup(vendor.Close)
	saveFetched(t, provider.Provider{ID: "oa", Name: "OpenAI", Chat: vendor.URL + "/v1", Key: "key"})
	s := New()
	kinds := func(q string) map[string]string {
		t.Helper()
		code, obj, raw, _ := request(t, s, "GET", "/v1/models"+q, "", "")
		if code != 200 {
			t.Fatalf("/v1/models%s: %d %s", q, code, raw)
		}
		out := map[string]string{}
		data, _ := obj["data"].([]any)
		for _, d := range data {
			m, _ := d.(map[string]any)
			id, _ := m["id"].(string)
			k, _ := m["kind"].(string)
			out[id] = cmp.Or(k, "chat")
		}
		return out
	}
	got := kinds("?kind=speech,transcription")
	if got["oa/tts-1"] != "speech" || got["oa/whisper-1"] != "transcription" || got["oa/gpt-4.1"] != "" {
		t.Errorf("?kind=speech,transcription: %v", got)
	}
	if got = kinds("?kind=all"); got["oa/tts-1"] != "speech" || got["oa/gpt-4o-transcribe"] != "transcription" || got["oa/gpt-4.1"] != "chat" {
		t.Errorf("?kind=all: %v", got)
	}
	if got = kinds(""); got["oa/tts-1"] != "" || got["oa/whisper-1"] != "" || got["oa/gpt-4.1"] != "chat" {
		t.Errorf("the default list: %v", got)
	}
}
