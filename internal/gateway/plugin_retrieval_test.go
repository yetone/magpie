package gateway

import (
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
)

// A plugin whose models are all on Gemini's API (XYenon's Google AI Studio
// plugin) still takes embeddings and speech: they go OpenAI-shaped to its
// fetch, at <its base>/embeddings and /audio/speech, for the plugin to
// put in its vendor's shape, with the model's own id. The old gateway
// turned them away 400, the provider having no chat base. A gateway key
// held to other models is refused, and each call is in the usage ledger.
func TestGooglePluginTakesEmbeddingsAndSpeech(t *testing.T) {
	t.Setenv("FAKE_GOOGLE", "1")
	t.Setenv("FAKE_KINDS", "1")
	var mu sync.Mutex
	sent := map[string][]string{}
	pid := besideFake(t, "google-ai-studio", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		sent[r.URL.Path] = append(sent[r.URL.Path], string(b))
		mu.Unlock()
		switch r.URL.Path {
		case "/v1/embeddings":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"object":"list","data":[{"object":"embedding","index":0,"embedding":[0.1,-0.2]}],"model":"gemini-embedding-001","usage":{"prompt_tokens":3,"total_tokens":3}}`)
		case "/v1/audio/speech":
			w.Header().Set("Content-Type", "audio/wav")
			io.WriteString(w, "RIFF-fake-wav")
		default:
			w.WriteHeader(404)
		}
	}))
	p, err := provider.Find(pid)
	if err != nil {
		t.Fatal(err)
	}
	if p.Base(provider.Chat) != "" {
		t.Fatalf("the provider has a chat base %q: every model of it should be on Gemini's API", p.Base(provider.Chat))
	}
	s := New()
	code, raw := postRetrieval(t, s, "/v1/embeddings", `{"model":"`+pid+`/gemini-embedding-001","input":"hello"}`)
	if code != 200 || !strings.Contains(raw, `"embedding":[0.1,-0.2]`) {
		t.Fatalf("embeddings: %d %s", code, raw)
	}
	code, _, audio := postSpeech(t, s, "/v1/audio/speech", `{"model":"`+pid+`/gemini-2.5-flash-preview-tts","input":"Hello from the magpie.","voice":"Kore"}`)
	if code != 200 || string(audio) != "RIFF-fake-wav" {
		t.Fatalf("speech: %d %s", code, audio)
	}
	mu.Lock()
	if e := sent["/v1/embeddings"]; len(e) != 1 || !strings.Contains(e[0], `"model":"gemini-embedding-001"`) || !strings.Contains(e[0], `"input":"hello"`) {
		t.Fatalf("embeddings were sent %v", e)
	}
	if a := sent["/v1/audio/speech"]; len(a) != 1 || !strings.Contains(a[0], `"model":"gemini-2.5-flash-preview-tts"`) || !strings.Contains(a[0], `"voice":"Kore"`) {
		t.Fatalf("speech was sent %v", a)
	}
	mu.Unlock()
	if rows := usageRows(t, "embeddings", 1); len(rows) != 1 || rows[0].Provider != pid || rows[0].Model != "gemini-embedding-001" || rows[0].Input != 3 || rows[0].Status != 200 {
		t.Fatalf("embeddings usage %+v", rows)
	}
	if rows := usageRows(t, "speech", 1); len(rows) != 1 || rows[0].Provider != pid || rows[0].Status != 200 {
		t.Fatalf("speech usage %+v", rows)
	}

	keys, secrets := newCaller(t, "Elsewhere")
	if _, err := access.Update("models-key", access.Change{Key: keys[0].ID, Models: []string{"elsewhere/*"}}); err != nil {
		t.Fatal(err)
	}
	h := s.Handler()
	if code, _, raw := asKey(t, h, secrets[0], "POST", "/v1/embeddings", `{"model":"`+pid+`/gemini-embedding-001","input":"hello"}`); code != 403 {
		t.Fatalf("a key held to other models: %d %s", code, raw)
	}
	if code, _, raw := asKey(t, h, secrets[0], "POST", "/v1/audio/speech", `{"model":"`+pid+`/gemini-2.5-flash-preview-tts","input":"hi"}`); code != 403 {
		t.Fatalf("a key held to other models, speech: %d %s", code, raw)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(sent["/v1/embeddings"]) != 1 || len(sent["/v1/audio/speech"]) != 1 {
		t.Fatalf("a refused key's request reached the plugin: %v", sent)
	}
}

func TestPluginSpeechCapabilityDiscovery(t *testing.T) {
	t.Setenv("FAKE_SPEECH_CAPABILITIES", "1")
	var mu sync.Mutex
	var sent []string
	pid := besideFake(t, "elevenlabs", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		sent = append(sent, r.URL.Path+" "+string(b))
		mu.Unlock()
		if r.URL.Path != "/v1/audio/speech" || !strings.Contains(string(b), `"model":"eleven_multilingual_v2"`) {
			http.Error(w, "unexpected speech request", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "audio/mpeg")
		io.WriteString(w, "ID3-plugin-speech")
	}))
	p, err := provider.Find(pid)
	if err != nil {
		t.Fatal(err)
	}
	// A picked chat model must not bypass the plugin's declared outputs
	p.Models = []string{"chat-tts"}
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}
	pp, ok := provider.PluginOf(pid)
	if !ok {
		t.Fatal("the plugin's model list is missing")
	}
	chat := slices.IndexFunc(pp.Models, func(m plugin.Model) bool { return m.ID == "chat-tts" })
	if chat < 0 || !pp.Models[chat].OutputsSaid || !slices.Equal(pp.Models[chat].Outputs, []string{"text", "audio"}) {
		t.Fatal("the host lost the chat model's declared text and audio outputs")
	}
	available := p.Available()
	chat = slices.IndexFunc(available, func(m catalog.Model) bool { return m.ID == "chat-tts" })
	if chat < 0 || !slices.Equal(available[chat].OutputModalities, []string{"text", "audio"}) {
		t.Fatal("the mixed-output model lost its chat capabilities")
	}
	want := []string{pid + "/eleven_multilingual_v2", pid + "/listed-voice"}
	if got := ServingAll("speech"); !slices.Equal(got, want) {
		t.Errorf("ServingAll(speech) = %v, want only audio-only models %v", got, want)
	}
	if got := FirstServing("speech"); got != want[0] {
		t.Errorf("FirstServing(speech) = %q, want %q", got, want[0])
	}
	for _, id := range []string{"chat-tts", "image-tts", "video-tts", "pdf-tts", "text-tts"} {
		if servesKind("speech")(*p, id) {
			t.Errorf("a model with non-audio output serves speech: %s", id)
		}
	}
	if !servesKind("speech")(*p, "eleven_v3") {
		t.Error("the plugin's apiId was not recognized as speech")
	}
	s := New()
	for _, ref := range []string{want[0], "eleven_multilingual_v2", "group/auto-speech:eleven_multilingual_v2"} {
		t.Run(ref, func(t *testing.T) {
			code, h, audio := postSpeech(t, s, "/v1/audio/speech", `{"model":"`+ref+`","input":"Hello","voice":"fixture"}`)
			if code != http.StatusOK || h.Get("Content-Type") != "audio/mpeg" || string(audio) != "ID3-plugin-speech" {
				t.Fatalf("speech = %d %q %q", code, h.Get("Content-Type"), audio)
			}
		})
	}
	mu.Lock()
	count := len(sent)
	mu.Unlock()
	if count != 3 {
		t.Errorf("the vendor received %d requests, want 3", count)
	}
	p.Models = []string{"chat-tts", "eleven_multilingual_v2"}
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}
	if _, _, err := provider.SetModelID(want[0], "read-aloud"); err != nil {
		t.Fatal(err)
	}
	if got := FirstServing("speech"); got != pid+"/read-aloud" {
		t.Errorf("speech model's local alias = %q", got)
	}
	if err := provider.SetDisabledModels([]string{pid + "/read-aloud"}); err != nil {
		t.Fatal(err)
	}
	if got := FirstServing("speech"); got != want[1] {
		t.Errorf("disabled speech model was not skipped: %q", got)
	}
	// a local id for a model whose apiId isn't its id is judged by what
	// its plugin says it gives too
	if p, err = provider.Find(pid); err != nil {
		t.Fatal(err)
	}
	p.Models = append(p.Models, "listed-voice")
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}
	if _, _, err := provider.SetModelID(want[1], "my-voice"); err != nil {
		t.Fatal(err)
	}
	if got := FirstServing("speech"); got != pid+"/my-voice" {
		t.Errorf("renamed audio-only model with its own apiId = %q, want %s/my-voice", got, pid)
	}
}
