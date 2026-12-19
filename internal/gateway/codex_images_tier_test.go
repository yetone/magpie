package gateway

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// codexToolAsk is Codex's image tool's call as codex-rs writes it
// (ext/image-generation's tool.rs, codex-api's ImageGenerationRequest):
// size "auto" every time, whatever the user set.
const codexToolAsk = `{"prompt":"a magpie","background":"opaque","model":"gpt-image-2","quality":"auto","size":"auto"}`

// codexToolEdit is its edit, of a 16:9 image of the conversation's, whose
// shape its size "auto" keeps.
func codexToolEdit() string {
	return `{"images":[{"image_url":"data:image/png;base64,` + base64.StdEncoding.EncodeToString(pngOf(1600, 900)) + `"}],"prompt":"a hat","background":"opaque","model":"gpt-image-2","quality":"auto","size":"auto"}`
}

// sizeCall is one images call an upstream was sent, its body read.
type sizeCall struct {
	path string
	body map[string]any
}

// sizeUpstream stands in for the ChatGPT backend or a provider's API: it
// answers a turn, draws on the images API and chat completions, notes each
// drawing's body, and turns a size away with a 400 when refuse says.
type sizeUpstream struct {
	mu     sync.Mutex
	calls  []sizeCall
	refuse func(map[string]any) bool
}

func (u *sizeUpstream) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	w.Header().Set("Content-Type", "application/json")
	if strings.HasSuffix(r.URL.Path, "/responses") {
		io.WriteString(w, `{"id":"resp-test","object":"response","status":"completed","model":"text","output":[{"type":"message","id":"msg-test","role":"assistant","content":[{"type":"output_text","text":"ok"}]}],"usage":{"input_tokens":1,"output_tokens":1}}`)
		return
	}
	var m map[string]any
	json.Unmarshal(b, &m)
	u.mu.Lock()
	u.calls = append(u.calls, sizeCall{r.URL.Path, m})
	refuse := u.refuse != nil && u.refuse(m)
	u.mu.Unlock()
	b64 := base64.StdEncoding.EncodeToString(pngBytes)
	switch {
	case refuse:
		w.WriteHeader(http.StatusBadRequest)
		io.WriteString(w, `{"error":{"message":"Invalid size","type":"invalid_request_error","param":"size"}}`)
	case strings.HasSuffix(r.URL.Path, "/chat/completions"):
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"ok","images":[{"type":"image_url","image_url":{"url":"data:image/png;base64,`+b64+`"}}]}}]}`)
	default:
		io.WriteString(w, `{"created":1,"data":[{"b64_json":"`+b64+`"}]}`)
	}
}

func (u *sizeUpstream) got() []sizeCall {
	u.mu.Lock()
	defer u.mu.Unlock()
	return append([]sizeCall(nil), u.calls...)
}

func (u *sizeUpstream) refusing(f func(map[string]any) bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.calls, u.refuse = nil, f
}

// sizedAway turns away any size but auto, as a vendor that takes no tier.
func sizedAway(m map[string]any) bool {
	s, ok := m["size"].(string)
	return ok && s != "auto"
}

func setImageResolution(t *testing.T, v string) {
	t.Helper()
	st := settings.Load()
	st.ImageResolution = v
	if err := settings.Save(st); err != nil {
		t.Fatal(err)
	}
}

// chatgptFaked points the ChatGPT backend at a fake.
func chatgptFaked(t *testing.T) *sizeUpstream {
	t.Helper()
	u := &sizeUpstream{}
	cg := httptest.NewServer(u)
	t.Cleanup(cg.Close)
	was := provider.CodexBase
	provider.CodexBase = cg.URL + "/backend-api/codex"
	t.Cleanup(func() { provider.CodexBase = was })
	return u
}

// Codex's image tool asks size "auto" every time, so the image resolution
// set in Settings never reached it, and GPT Image 2 drew at its own
// 1254x1254 (hxy920830 on X). Relayed to ChatGPT on Codex's own sign-in,
// the call is asked the tier's size within GPT Image 2's limits; a size
// Codex names is its own; and one ChatGPT turns away is asked again as
// Codex sent it.
func TestCodexImageToolAsksTheSetResolution(t *testing.T) {
	codexSignedIn(t)
	chatgpt := chatgptFaked(t)
	s := New()
	sizes := func() (out []string) {
		for _, c := range chatgpt.got() {
			out = append(out, c.path+" "+c.body["size"].(string))
		}
		return out
	}
	ask := func(path, body string) {
		t.Helper()
		if w := codexBackendCall(t, s, path, body); w.Code != 200 || !strings.Contains(w.Body.String(), `"b64_json"`) {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
	}

	// nothing set: as Codex asked
	ask("/images/generations", codexToolAsk)
	if got := strings.Join(sizes(), ","); got != "/backend-api/codex/images/generations auto" {
		t.Fatalf("nothing set: %s", got)
	}
	// a drawing at the tier's square, an edit at its image's shape, each
	// within GPT Image 2's limits (1K's 16:9 is 1024x576, too few pixels)
	for tier, want := range map[string][2]string{"1K": {"1024x1024", "1088x608"}, "2K": {"2048x2048", "2048x1152"}, "4K": {"2880x2880", "3840x2160"}} {
		setImageResolution(t, tier)
		chatgpt.refusing(nil)
		ask("/images/generations", codexToolAsk)
		ask("/images/edits", codexToolEdit())
		if got := strings.Join(sizes(), ","); got != "/backend-api/codex/images/generations "+want[0]+",/backend-api/codex/images/edits "+want[1] {
			t.Errorf("%s: ChatGPT was asked %s", tier, got)
		}
	}
	// the rest of Codex's call goes as it came
	if m := chatgpt.got()[1].body; m["model"] != "gpt-image-2" || m["quality"] != "auto" || m["background"] != "opaque" || m["prompt"] != "a hat" || m["images"] == nil {
		t.Errorf("edit sent as %v", m)
	}

	setImageResolution(t, "2K")
	chatgpt.refusing(nil)
	ask("/images/generations", strings.Replace(codexToolAsk, `"auto"}`, `"1536x1024"}`, 1))
	if got := strings.Join(sizes(), ","); got != "/backend-api/codex/images/generations 1536x1024" {
		t.Errorf("Codex's own size: %s", got)
	}

	chatgpt.refusing(sizedAway)
	ask("/images/generations", codexToolAsk)
	if got := strings.Join(sizes(), ","); got != "/backend-api/codex/images/generations 2048x2048,/backend-api/codex/images/generations auto" {
		t.Errorf("a size turned away: %s", got)
	}
}

// With more ChatGPT accounts than the sign-in, Codex's call is drawn on
// the pool through magpie's images API (codexDrawsOnPool): at the tier
// too, and at the model's own size where that is turned away.
func TestCodexImageToolOnThePoolAsksTheSetResolution(t *testing.T) {
	codexSignedIn(t, "spare@example.com")
	chatgpt := chatgptFaked(t)
	setImageResolution(t, "2K")
	s := New()
	for _, path := range []string{"/images/generations", "/images/edits"} {
		body := codexToolAsk
		if path == "/images/edits" {
			body = codexToolEdit()
		}
		chatgpt.refusing(nil)
		if w := codexBackendCall(t, s, path, body); w.Code != 200 {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
		want := map[string]string{"/images/generations": "2048x2048", "/images/edits": "2048x1152"}[path]
		if got := chatgpt.got(); len(got) != 1 || got[0].path != "/backend-api/codex"+path || got[0].body["size"] != want {
			t.Fatalf("%s: ChatGPT was asked %v", path, got)
		}
	}
	chatgpt.refusing(sizedAway)
	if w := codexBackendCall(t, s, "/images/generations", codexToolAsk); w.Code != 200 {
		t.Fatalf("turned away: %d %s", w.Code, w.Body)
	}
	if got := chatgpt.got(); len(got) < 2 || got[0].body["size"] != "2048x2048" || sizedAway(got[len(got)-1].body) {
		t.Fatalf("turned away: ChatGPT was asked %v", got)
	}
}

// codexTierSetup is codexImagesSetup with the calls' bodies kept: Codex
// signed in to ChatGPT, faked, and a relay reached with a key at a
// Responses base, whose list has the image models named.
func codexTierSetup(t *testing.T, images ...string) (chatgpt, relay *sizeUpstream) {
	t.Helper()
	codexSignedIn(t)
	chatgpt, relay = chatgptFaked(t), &sizeUpstream{}
	up := httptest.NewServer(relay)
	t.Cleanup(up.Close)
	p := provider.Provider{ID: "relay", Name: "Relay", Responses: up.URL + "/v1", Key: "relay-key"}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	models := []catalog.Model{{ID: "text"}}
	for _, m := range images {
		models = append(models, catalog.Model{ID: m, Draws: true})
	}
	if err := catalog.SaveLive("relay", p.Responses, models); err != nil {
		t.Fatal(err)
	}
	return chatgpt, relay
}

// Drawn where Codex Images says, at a relay's own API (the native route):
// asked the tier's size, and as Codex asked where the relay turns it away,
// Codex answered with the drawing either way.
func TestCodexImageToolAtARelayAsksTheSetResolution(t *testing.T) {
	chatgpt, relay := codexTierSetup(t, "gpt-image-2")
	setCodexImages(t, settings.CodexImagesSession)
	setImageResolution(t, "4K")
	s := New()
	codexRelayTurn(t, s)
	for _, path := range []string{"/images/generations", "/images/edits"} {
		body := codexToolAsk
		if path == "/images/edits" {
			body = codexToolEdit()
		}
		relay.refusing(nil)
		if w := codexBackendCall(t, s, path, body); w.Code != 200 {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
		want := map[string]string{"/images/generations": "2880x2880", "/images/edits": "3840x2160"}[path]
		if got := relay.got(); len(got) != 1 || got[0].path != "/v1"+path || got[0].body["size"] != want {
			t.Fatalf("%s: the relay was asked %v", path, got)
		}
	}
	relay.refusing(sizedAway)
	w := codexBackendCall(t, s, "/images/generations", codexToolAsk)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"b64_json"`) || strings.Contains(w.Body.String(), "Invalid size") {
		t.Fatalf("turned away: %d %s", w.Code, w.Body)
	}
	if got := relay.got(); len(got) != 2 || got[0].body["size"] != "2880x2880" || got[1].body["size"] != "auto" {
		t.Fatalf("turned away: the relay was asked %v", got)
	}
	if n := len(chatgpt.got()); n != 0 {
		t.Fatalf("ChatGPT was asked %d times", n)
	}
}

// Drawn through magpie's images API (a caller held to models) on a model
// that draws on chat completions: the tier goes as its image_size.
func TestCodexImageToolOnChatAsksTheSetResolution(t *testing.T) {
	fresh(t)
	relay := &sizeUpstream{}
	up := httptest.NewServer(relay)
	t.Cleanup(up.Close)
	const model = "relay/gemini-3-pro-image-preview"
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Chat: up.URL + "/v1", Key: "relay-key", Models: []string{"gemini-3-pro-image-preview"}}); err != nil {
		t.Fatal(err)
	}
	setCodexImages(t, model)
	setImageResolution(t, "2K")
	s := New()
	r := httptest.NewRequest(http.MethodPost, CodexPath+"/images/generations", nil)
	r.Header.Set("Content-Type", "application/json")
	r = r.WithContext(access.WithIdentity(r.Context(), access.Identity{Models: []string{model}}))
	w := httptest.NewRecorder()
	if !s.codexDrawsWhereSet(w, r, "/images/generations", []byte(codexToolAsk)) || w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	got := relay.got()
	if len(got) != 1 || got[0].path != "/v1/chat/completions" {
		t.Fatalf("the relay was asked %v", got)
	}
	if c, _ := got[0].body["image_config"].(map[string]any); c["image_size"] != "2K" {
		t.Fatalf("image_config %v", got[0].body["image_config"])
	}
}

// Drawn on a Remote magpie (Codex Images on one of its image models): the
// tier set here goes on as resolution, and that magpie asks its vendor the
// tier's size.
func TestCodexImageToolOnARemoteMagpieAsksTheSetResolution(t *testing.T) {
	_, e := tierEaseled(t, pngBytes)
	_, secrets := newCaller(t, "Laptop") // shares the gateway
	h := lanGuard(New().Handler())
	var mu sync.Mutex
	var heard []map[string]any
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.RemoteAddr = "192.168.1.9:5000" // another computer
		if strings.HasPrefix(r.URL.Path, "/v1/images/") {
			b, _ := io.ReadAll(r.Body)
			var m map[string]any
			json.Unmarshal(b, &m)
			mu.Lock()
			heard = append(heard, m)
			mu.Unlock()
			r.Body = io.NopCloser(bytes.NewReader(b))
		}
		h.ServeHTTP(w, r)
	}))
	t.Cleanup(host.Close)
	id, err := provider.Add(provider.Provider{ID: "office", Name: "Office", Key: secrets[0], Preset: provider.RemoteMagpiePreset, Chat: strings.TrimPrefix(host.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	office, _ := provider.Find(id)
	if _, err := office.Fetch(context.Background()); err != nil {
		t.Fatal(err)
	}
	setCodexImages(t, id+"/relay/gpt-image-2")
	setImageResolution(t, "2K")
	if w := codexBackendCall(t, New(), "/images/generations", codexToolAsk); w.Code != 200 || !strings.Contains(w.Body.String(), `"b64_json"`) {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(heard) != 1 || heard[0]["resolution"] != "2K" {
		t.Fatalf("the remote magpie was asked %v", heard)
	}
	if sent := e.sent(); len(sent) != 1 || sent[0]["size"] != "2048x2048" {
		t.Fatalf("its vendor was asked %v", sent)
	}
}

// What Codex's call is asked at: the tier set where it names no size of
// its own (none, or auto) and no resolution.
func TestCodexAskedTier(t *testing.T) {
	fresh(t)
	setImageResolution(t, "4K")
	for body, want := range map[string]string{
		codexToolAsk:                                       "4K",
		`{"prompt":"p","model":"gpt-image-2"}`:             "4K",
		`{"prompt":"p","size":null}`:                       "4K",
		`{"prompt":"p","size":" AUTO "}`:                   "4K",
		`{"prompt":"p","size":"1024x1536"}`:                "",
		`{"prompt":"p","size":"auto","resolution":"1K"}`:   "",
		`{"prompt":"p","size":"auto","resolution":"auto"}`: "",
		`{"prompt":"p","size":{"w":1}}`:                    "",
		`not json`:                                         "",
	} {
		if got := codexAskedTier([]byte(body)); got != want {
			t.Errorf("%s: %q, want %q", body, got, want)
		}
	}
	if got := codexTierSize([]byte(`{"model":"gpt-image-1.5","size":"auto"}`), "4K"); got != "" {
		t.Errorf("GPT Image 1.5 asked %q", got)
	}
	// an edit's image that can't be read is drawn at the tier's square
	if got := codexTierSize([]byte(`{"model":"gpt-image-2","images":[{"image_url":"data:image/png;base64,`+base64.StdEncoding.EncodeToString(pngBytes)+`"}]}`), "2K"); got != "2048x2048" {
		t.Errorf("an unread image's edit asked %q", got)
	}
	// a model of fixed sizes is asked no shape as its size
	wide := []picture{{Mime: "image/png", Data: pngOf(1600, 900)}}
	if got := imagesAPISize(provider.Provider{}, "gpt-image-1", drawing{Tier: "2K", Images: wide}); got != "" {
		t.Errorf("GPT Image 1's edit asked %q", got)
	}
	if got := imagesAPISize(provider.Provider{}, "gpt-image-2", drawing{Tier: "2K", Size: "auto", Images: wide}); got != "2048x1152" {
		t.Errorf("GPT Image 2's edit asked %q", got)
	}
}
