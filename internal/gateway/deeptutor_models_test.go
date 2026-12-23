package gateway

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// deepTutorServices is model_services of DeepTutor v1.7.7
// (deeptutor/services/settings/provider_probe.py), what it reads a model's
// kinds from, in the fields a row of magpie's could have: architecture,
// inference_metadata and supportedGenerationMethods never are in one.
// None: DeepTutor shows the model on every page, as unverified.
func deepTutorServices(t *testing.T, m map[string]any) []string {
	t.Helper()
	for _, k := range []string{"architecture", "inference_metadata", "supportedGenerationMethods", "supported_generation_methods"} {
		if _, ok := m[k]; ok {
			t.Fatalf("%v has %s, which DeepTutor reads a kind from too: port it here", m["id"], k)
		}
	}
	if _, ok := m["capabilities"].([]any); ok {
		t.Fatalf("%v has a list of capabilities, which DeepTutor reads a kind from too: port it here", m["id"])
	}
	outs := map[string]bool{}
	if l, ok := m["output_modalities"].([]any); ok {
		for _, o := range l {
			outs[strings.ToLower(o.(string))] = true
		}
	}
	var s []string
	if m["type"] == "embedding" || outs["embeddings"] {
		s = append(s, "embedding")
	}
	if outs["text"] && !slices.Contains(s, "embedding") {
		s = append(s, "llm")
	}
	if outs["audio"] {
		s = append(s, "tts")
	}
	if m["type"] == "transcription" || m["type"] == "speech-to-text" {
		s = append(s, "stt")
	}
	if outs["image"] {
		s = append(s, "imagegen")
	}
	if outs["video"] {
		s = append(s, "videogen")
	}
	slices.Sort(s)
	return s
}

// newKindsRelay is a provider "relay" whose list has a model of each kind,
// one that says it writes sound as well as text, and one nothing is known
// of; and one "typed", of models its user typed in: one that magpie lists
// both to chat with and to draw with, and one it knows nothing of.
func newKindsRelay(t *testing.T) http.Handler {
	t.Helper()
	fresh(t)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"object":"list","data":[`+
			`{"id":"talker-1","object":"model","modalities":{"input":["text"],"output":["text"]}},`+
			`{"id":"talker-sound-1","object":"model","modalities":{"input":["text"],"output":["text","audio"]}},`+
			`{"id":"gemini-9-flash-image","object":"model","modalities":{"input":["text","image"],"output":["text","image"]}},`+
			`{"id":"gpt-image-2","object":"model"},`+
			`{"id":"mystery-7","object":"model"},`+
			`{"id":"BAAI/bge-m3","object":"model"},`+
			`{"id":"text-embedding-3-small","object":"model"},`+
			`{"id":"BAAI/bge-reranker-v2-m3","object":"model"},`+
			`{"id":"vid-1","object":"model","kind":"video"},`+
			`{"id":"say-tts-1","object":"model"},`+
			`{"id":"whisper-1","object":"model"}]}`)
	}))
	t.Cleanup(up.Close)
	saveFetched(t, provider.Provider{ID: "relay", Name: "Relay", Chat: up.URL + "/v1", Key: "k",
		Models: []string{"talker-1", "talker-sound-1", "mystery-7"}})
	if err := provider.Save(provider.Provider{ID: "typed", Name: "Typed", Chat: up.URL + "/v1", Key: "k",
		Models: []string{"gemini-9-flash-image", "mystery-8"}}); err != nil {
		t.Fatal(err)
	}
	return New().Handler()
}

func listBody(t *testing.T, h http.Handler, path string, header map[string]string) []byte {
	t.Helper()
	r := httptest.NewRequest("GET", path, nil)
	for k, v := range header {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("%s %v: %d %s", path, header, w.Code, w.Body)
	}
	return w.Body.Bytes()
}

func listRows(t *testing.T, body []byte) []map[string]any {
	t.Helper()
	var l struct{ Data []map[string]any }
	if err := json.Unmarshal(body, &l); err != nil {
		t.Fatalf("%v: %s", err, body)
	}
	return l.Data
}

var deepTutorKey = map[string]string{"Authorization": "Bearer " + TokenFor("deeptutor"), "User-Agent": "Python/3.12 aiohttp/3.13.2"}

// anan_0615 on X: with magpie as its provider, DeepTutor had no model to
// pick but for chat, neither for embeddings nor for text to speech. Its
// pages all ask the plain /v1/models, so the list its key is answered has
// a model of each kind it has a page for, marked as it reads one.
func TestDeepTutorIsListedEachKind(t *testing.T) {
	h := newKindsRelay(t)
	services := func(path string) map[string][]string {
		t.Helper()
		got := map[string][]string{}
		for _, m := range listRows(t, listBody(t, h, path, deepTutorKey)) {
			id, _ := m["id"].(string)
			if _, twice := got[id]; twice {
				t.Errorf("%s: %s is listed twice; DeepTutor keeps the last alone", path, id)
			}
			got[id] = deepTutorServices(t, m)
		}
		return got
	}
	want := map[string][]string{
		"relay/talker-1":               {"llm"},
		"relay/talker-sound-1":         {"llm"},      // no model of /v1/audio/speech
		"relay/gemini-9-flash-image":   {"imagegen"}, // in no list to chat with
		"typed/gemini-9-flash-image":   {"imagegen", "llm"},
		"typed/mystery-8":              nil,
		"relay/gpt-image-2":            {"imagegen"},
		"relay/mystery-7":              nil, // not called a chat model
		"relay/BAAI/bge-m3":            {"embedding"},
		"relay/text-embedding-3-small": {"embedding"},
		"relay/say-tts-1":              {"tts"},
		"relay/whisper-1":              {"stt"},
	}
	got := services("/v1/models")
	for id, w := range want {
		g, listed := got[id]
		if !listed || !slices.Equal(g, w) {
			t.Errorf("%s: listed %v as %v, want %v", id, listed, g, w)
		}
	}
	// it has no page for a rerank model, and asks for a video at neither
	// of the paths magpie serves one
	for _, id := range []string{"relay/BAAI/bge-reranker-v2-m3", "relay/vid-1"} {
		if g, listed := got[id]; listed {
			t.Errorf("%s is listed, as %v", id, g)
		}
	}

	// a model disabled in magpie is on none of its pages
	if err := provider.DisableModels("relay/BAAI/bge-m3", "relay/say-tts-1", "relay/talker-1"); err != nil {
		t.Fatal(err)
	}
	got = services("/v1/models")
	for _, id := range []string{"relay/BAAI/bge-m3", "relay/say-tts-1", "relay/talker-1"} {
		if _, listed := got[id]; listed {
			t.Errorf("%s is disabled, and listed", id)
		}
	}
	if !slices.Equal(got["relay/text-embedding-3-small"], []string{"embedding"}) {
		t.Errorf("with others disabled: %v", got)
	}
}

// What the user says a model makes goes before what its name or list says,
// and a kind asked for by name is still the only one listed.
func TestDeepTutorListFollowsTheUsersKinds(t *testing.T) {
	h := newKindsRelay(t)
	for ref, kind := range map[string]string{"relay/talker-1": provider.KindSpeech, "relay/mystery-7": provider.KindTranscription} {
		if err := provider.SetModelKind(ref, kind); err != nil {
			t.Fatal(err)
		}
	}
	got := map[string][]string{}
	for _, m := range listRows(t, listBody(t, h, "/v1/models", deepTutorKey)) {
		got[m["id"].(string)] = deepTutorServices(t, m)
	}
	if !slices.Equal(got["relay/talker-1"], []string{"tts"}) || !slices.Equal(got["relay/mystery-7"], []string{"stt"}) {
		t.Errorf("marked speech: %v, marked transcription: %v", got["relay/talker-1"], got["relay/mystery-7"])
	}

	rows := listRows(t, listBody(t, h, "/v1/models?kind=embedding", deepTutorKey))
	if len(rows) != 2 {
		t.Errorf("?kind=embedding: %v", rows)
	}
	for _, m := range rows {
		if m["kind"] != catalog.ServesEmbedding || m["output_modalities"] != nil {
			t.Errorf("?kind=embedding: %v", m)
		}
	}
	if text := string(listBody(t, h, "/v1/models?format=text", deepTutorKey)); strings.Contains(text, "bge") || strings.Contains(text, "tts") || !strings.Contains(text, "relay/mystery-7\n") {
		t.Errorf("?format=text lists more than chat models:\n%s", text)
	}
}

// No other client's list has anything of DeepTutor's: the plain list is
// byte for byte DeepTutor's own chat rows with the one field its key adds
// taken out, and the kinds listed to whoever asks for them and to Cherry
// Studio say no more than they did.
func TestDeepTutorsListIsItsOwn(t *testing.T) {
	h := newKindsRelay(t)
	plain := listBody(t, h, "/v1/models", nil)
	var chat []map[string]any
	marked := 0
	for _, m := range listRows(t, listBody(t, h, "/v1/models", deepTutorKey)) {
		if m["kind"] != nil {
			continue
		}
		if m["output_modalities"] != nil {
			marked++
			delete(m, "output_modalities")
		}
		chat = append(chat, m)
	}
	if marked == 0 {
		t.Error("DeepTutor's own list marks no chat model")
	}
	w := httptest.NewRecorder()
	writeJSON(w, 200, map[string]any{"object": "list", "data": chat, "has_more": false,
		"first_id": chat[0]["id"], "last_id": chat[len(chat)-1]["id"]})
	var was any
	json.Unmarshal(plain, &was)
	again := httptest.NewRecorder()
	writeJSON(again, 200, was)
	if !bytes.Equal(again.Body.Bytes(), w.Body.Bytes()) {
		t.Errorf("DeepTutor's chat rows aren't the plain list's:\n%s\nplain:\n%s", w.Body, again.Body)
	}

	for name, c := range map[string]struct {
		path   string
		header map[string]string
	}{
		"plain":     {"/v1/models", nil},
		"python":    {"/v1/models", map[string]string{"User-Agent": deepTutorKey["User-Agent"]}},
		"opencode":  {"/v1/models", map[string]string{"User-Agent": "opencode/1.2.3"}},
		"alma":      {"/v1/models", map[string]string{"Authorization": "Bearer " + TokenFor("alma")}},
		"cherry":    {"/v1/models", map[string]string{"User-Agent": cherryUA}},
		"every one": {"/v1/models?kind=all", nil},
	} {
		body := listBody(t, h, c.path, c.header)
		if (name == "plain" || name == "python") && !bytes.Equal(body, plain) {
			t.Errorf("%s: the list changed after DeepTutor's:\n%s\nwas:\n%s", name, body, plain)
		}
		for _, m := range listRows(t, body) {
			switch k := m["kind"]; {
			case m["type"] != "model":
				t.Errorf("%s: %v is of type %v", name, m["id"], m["type"])
			case k != "image" && k != "video" && m["output_modalities"] != nil:
				t.Errorf("%s: %v says output_modalities %v", name, m["id"], m["output_modalities"])
			}
		}
	}
}
