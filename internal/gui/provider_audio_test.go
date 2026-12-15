package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// audioProvider is a saved relay whose list has a chat model that takes
// audio, a transcription, a speech and an embedding model.
func audioProvider(t *testing.T, id string) provider.Provider {
	t.Helper()
	p := provider.Provider{ID: id, Name: "Audio relay", Key: "fixture", Chat: "http://127.0.0.1:1/v1", Models: []string{"chat"}}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive(p.ID, p.Chat, []catalog.Model{
		{ID: "chat", InputModalities: []string{"text", "audio"}, OutputModalities: []string{"text", "audio"}},
		{ID: "whisper-1", Serves: catalog.ServesTranscription},
		{ID: "voice-vendor", Name: "Vendor voice", Serves: catalog.ServesSpeech},
		{ID: "embed-1", Serves: catalog.ServesEmbedding},
	}); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestProviderInfoListsAudioModels(t *testing.T) {
	sandboxHome(t)
	p := audioProvider(t, "relay")
	if err := settings.Save(settings.Settings{ModelIDs: map[string]string{"relay/read-aloud": "voice-vendor"}, ModelNames: map[string]string{"relay/read-aloud": "My voice"}}); err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(providerInfo(p, nil))
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		TranscribeIDs []string          `json:"transcribeIds"`
		SpeechIDs     []string          `json:"speechIds"`
		AudioNames    map[string]string `json:"audioNames"`
		APIModels     bool              `json:"apiModels"`
		Models        []modelJSON       `json:"models"`
	}
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got.TranscribeIDs, []string{"whisper-1"}) || !slices.Equal(got.SpeechIDs, []string{"read-aloud"}) || got.AudioNames["read-aloud"] != "My voice" {
		t.Fatalf("the provider editor lost typed audio models or their local names: %s", b)
	}
	if !got.APIModels {
		t.Fatalf("a provider with audio models isn't said to have rows to draw: %s", b)
	}
	if len(got.Models) != 1 || got.Models[0].ID != "chat" {
		t.Fatalf("audio models leaked into the chat picker: %+v", got.Models)
	}
}

func TestCallerKeyModelsOfferAPIModels(t *testing.T) {
	sandboxHome(t)
	p := audioProvider(t, "relay")
	if err := settings.Save(settings.Settings{ModelIDs: map[string]string{"relay/read-aloud": "voice-vendor"}, ModelNames: map[string]string{"relay/read-aloud": "My voice"}}); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	callerKeyRoutes(mux)
	request := func(method, path, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
		return w
	}
	models := func() []keyModelJSON {
		t.Helper()
		w := request("GET", "/api/caller-keys/models", "")
		var got struct{ Models []keyModelJSON }
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &got) != nil {
			t.Fatal(w.Code, w.Body)
		}
		return got.Models
	}
	got := models()
	for _, want := range []struct{ id, name string }{{"relay/whisper-1", "whisper-1"}, {"relay/read-aloud", "My voice"}, {"relay/embed-1", "embed-1"}} {
		if !slices.ContainsFunc(got, func(m keyModelJSON) bool { return m.ID == want.id && m.Name == want.name && m.Provider == "relay" }) {
			t.Errorf("gateway key cannot pick %s by its local name: %+v", want.id, got)
		}
	}
	for _, m := range got {
		if m.ID != "relay/chat" && m.ID != "relay/whisper-1" && m.ID != "relay/read-aloud" && m.ID != "relay/embed-1" {
			t.Errorf("unrelated or upstream model offered: %+v", m)
		}
	}
	var keys struct {
		Keys   []access.Key
		Secret string
	}
	w := request("POST", "/api/caller-keys/add-key", `{"name":"Audio only"}`)
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &keys) != nil || len(keys.Keys) != 1 {
		t.Fatal(w.Code, w.Body)
	}
	secret := keys.Secret
	w = request("POST", "/api/caller-keys/models-key", `{"key":"`+keys.Keys[0].ID+`","models":["relay/read-aloud"]}`)
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &keys) != nil || !slices.Equal(keys.Keys[0].Models, []string{"relay/read-aloud"}) {
		t.Fatal("the saved key did not retain the exact audio allowlist", w.Code, w.Body)
	}
	who, ok := access.Authenticate(secret)
	if !ok || !who.Allows("relay/read-aloud") || who.Allows("relay/voice-vendor") || who.Allows("relay/whisper-1") || who.Allows("relay/chat") {
		t.Fatal("the saved audio pick widened the key's actual model permissions")
	}
	if err := provider.SetDisabledModels([]string{"relay/read-aloud"}); err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(models(), func(m keyModelJSON) bool { return m.ID == "relay/read-aloud" }) {
		t.Error("a disabled audio model is offered")
	}
	for _, state := range []string{"off", "none"} {
		p.Off, p.NoModels = state == "off", state == "none"
		if p.NoModels {
			p.Models = nil
		}
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
		if slices.ContainsFunc(models(), func(m keyModelJSON) bool { return m.ID == "relay/whisper-1" }) {
			t.Errorf("audio model offered when provider is %s", state)
		}
	}
}

func TestProviderListPreviewsAudioModels(t *testing.T) {
	sandboxHome(t)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"data":[{"id":"chat"},{"id":"whisper-1"},{"id":"tts-1"}]}`))
	}))
	defer up.Close()
	mux := http.NewServeMux()
	providerRoutes(mux, nil)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/provider/list", strings.NewReader(`{"typed":true,"key":"fixture","chat":"`+up.URL+`/v1"}`)))
	var got struct {
		Models        []struct{ ID string }
		TranscribeIDs []string
		SpeechIDs     []string
		APIModels     bool
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &got) != nil {
		t.Fatal(w.Code, w.Body)
	}
	if !slices.Equal(got.TranscribeIDs, []string{"whisper-1"}) || !slices.Equal(got.SpeechIDs, []string{"tts-1"}) || len(got.Models) != 1 || got.Models[0].ID != "chat" {
		t.Fatalf("the unsaved provider preview lost audio model types: %s", w.Body)
	}
	if !got.APIModels {
		t.Fatalf("the preview doesn't say it has audio rows to draw: %s", w.Body)
	}
	if len(provider.All()) != 0 {
		t.Fatal("previewing audio models saved the provider")
	}
}

func TestProviderInfoListsCodexDictation(t *testing.T) {
	sandboxHome(t)
	p := provider.Provider{
		ID:        "codex",
		Name:      "ChatGPT",
		Responses: provider.CodexBase,
		Account:   &provider.Account{Agent: "codex", User: "me@example.com"},
	}
	b, err := json.Marshal(providerInfo(p, nil))
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		TranscribeIDs []string          `json:"transcribeIds"`
		AudioNames    map[string]string `json:"audioNames"`
		APIModels     bool              `json:"apiModels"`
	}
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got.TranscribeIDs, []string{provider.CodexTranscriber}) || got.AudioNames[provider.CodexTranscriber] != "Dictation" || !got.APIModels {
		t.Fatalf("providerInfo(codex) = %s, want codex-transcribe (Dictation) and apiModels=true", b)
	}
}
