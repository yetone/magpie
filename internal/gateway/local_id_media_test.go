package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/coder/websocket"
	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/provider"
)

// mediaShop is a relay with OpenAI's APIs that are no chat. It knows its
// models by its own ids alone, as every vendor does, and answers another
// 404; the model each path was asked for is kept.
type mediaShop struct {
	mu    sync.Mutex
	asked map[string][]string
}

func (m *mediaShop) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var model string
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		model = r.FormValue("model")
	} else {
		b, _ := io.ReadAll(r.Body)
		model = gjson.GetBytes(b, "model").String()
	}
	m.mu.Lock()
	m.asked[r.URL.Path] = append(m.asked[r.URL.Path], model)
	m.mu.Unlock()
	own, answer := "", ""
	switch r.URL.Path {
	case "/v1/embeddings":
		own, answer = "embed-1", `{"object":"list","data":[{"object":"embedding","index":0,"embedding":[0.1,-0.2]}],"model":"embed-1","usage":{"prompt_tokens":5,"total_tokens":5}}`
	case "/v1/rerank":
		own, answer = "rerank-1", `{"model":"rerank-1","results":[{"index":0,"relevance_score":0.9}],"usage":{"total_tokens":12}}`
	case "/v1/audio/speech":
		own = "tts-1"
	case "/v1/audio/transcriptions":
		own, answer = "whisper-1", `{"text":"Hello from the magpie."}`
	case "/v1/images/generations":
		own, answer = "gpt-image-1", `{"created":1790000000,"data":[{"b64_json":"iVBORw0KGgo="}]}`
	case "/v1/videos":
		own, answer = "vid-1", `{"id":"video_1","object":"video","status":"queued","model":"vid-1"}`
	}
	w.Header().Set("Content-Type", "application/json")
	if own == "" || model != own {
		w.WriteHeader(404)
		io.WriteString(w, `{"error":{"message":"The model '`+model+`' does not exist","type":"invalid_request_error","code":"model_not_found"}}`)
		return
	}
	if r.URL.Path == "/v1/audio/speech" {
		w.Header().Set("Content-Type", "audio/mpeg")
		w.Write(mp3)
		return
	}
	io.WriteString(w, answer)
}

// An embedding, rerank, speech, transcription, image or video model the
// user lists by an id of their own is asked of its provider by the
// provider's own id, by either id: the vendor was asked for the user's
// name of it, which it doesn't have, and answered 404.
func TestRenamedMediaModelsAskedByTheirOwnID(t *testing.T) {
	fresh(t)
	shop := &mediaShop{asked: map[string][]string{}}
	up := httptest.NewServer(shop)
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "shop", Name: "Shop", Chat: up.URL + "/v1", Key: "key",
		Models: []string{"embed-1", "rerank-1", "tts-1", "whisper-1", "gpt-image-1", "vid-1"}}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetModelKind("shop/vid-1", provider.KindVideo); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetModelKind("shop/gpt-image-1", provider.KindImage); err != nil {
		t.Fatal(err)
	}
	s := New()
	for _, c := range []struct{ path, own, listed, rest string }{
		{"/v1/embeddings", "embed-1", "vectors", `"input":"hi"`},
		{"/v1/rerank", "rerank-1", "ranks", `"query":"hi","documents":["a"]`},
		{"/v1/audio/speech", "tts-1", "say", `"input":"hi","voice":"alloy"`},
		{"/v1/audio/transcriptions", "whisper-1", "hear", ""},
		{"/v1/images/generations", "gpt-image-1", "paint", `"prompt":"a magpie"`},
		{"/v1/videos", "vid-1", "film", `"prompt":"a magpie"`},
	} {
		if _, _, err := provider.SetModelID("shop/"+c.own, c.listed); err != nil {
			t.Fatal(err)
		}
		// by the user's id, and by the vendor's, which a file magpie
		// doesn't write may still have
		for _, id := range []string{c.listed, c.own} {
			ctype, body := "application/json", `{"model":"shop/`+id+`",`+c.rest+`}`
			if c.rest == "" {
				var form []byte
				form, ctype = audioFormBody(t, "model", "shop/"+id)
				body = string(form)
			}
			code, _, raw := postAudio(t, s, c.path, ctype, []byte(body))
			shop.mu.Lock()
			got := slices.Clone(shop.asked[c.path])
			shop.asked[c.path] = nil
			shop.mu.Unlock()
			if code != 200 || !slices.Equal(got, []string{c.own}) {
				t.Errorf("%s as %s: %d, the vendor was asked for %q, not %s: %.200s", c.path, id, code, got, c.own, raw)
			}
		}
	}
}

// The model's own id says which of a vendor's APIs it is on, whatever the
// user lists it by: an Ark key's Seedance model stays a video model asked
// at Ark's tasks.
func TestRenamedSeedanceStaysAVideoModel(t *testing.T) {
	fresh(t)
	a := newArkKeyVideos(t)
	was := isArk
	isArk = func(p provider.Provider) bool { return p.ID == "ark" }
	t.Cleanup(func() { isArk = was })
	const own = "doubao-seedance-2-0-260128"
	if err := provider.Save(provider.Provider{ID: "ark", Name: "Volcengine Ark", Chat: a.URL + "/api/v3", Key: "key", Models: []string{own}}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := provider.SetModelID("ark/"+own, "seedance"); err != nil {
		t.Fatal(err)
	}
	p, err := provider.Find("ark")
	if err != nil {
		t.Fatal(err)
	}
	if ms := Videomakers(*p); len(ms) != 1 || ms[0].ID != "seedance" {
		t.Fatalf("the key's video models: %+v", ms)
	}
	code, obj, raw, _ := request(t, New(), http.MethodPost, "/v1/videos", "application/json", `{"model":"ark/seedance","prompt":"a magpie","seconds":"5"}`)
	if code != 200 || obj["model"] != "ark/seedance" {
		t.Fatalf("%d %s", code, raw)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	var sent struct{ Model string }
	if len(a.bodies) != 1 || a.paths[0] != "POST /api/v3/contents/generations/tasks" {
		t.Fatalf("asked %v", a.paths)
	}
	if err := json.Unmarshal([]byte(a.bodies[0]), &sent); err != nil || sent.Model != own {
		t.Fatalf("Ark was asked for %q, not %s", sent.Model, own)
	}
}

// A Gemini TTS model of Vertex AI's under the user's own name is still
// asked on generateContent, by Google's name for it.
func TestRenamedGeminiSpeechOnVertex(t *testing.T) {
	s, v := vertexSpeaker(t)
	if _, _, err := provider.SetModelID("google-vertex/gemini-2.5-flash-preview-tts", "say"); err != nil {
		t.Fatal(err)
	}
	code, h, got := postSpeech(t, s, "/v1/audio/speech", `{"model":"google-vertex/say","input":"hi","voice":"coral"}`)
	if code != 200 || h.Get("Content-Type") != "audio/wav" {
		t.Fatalf("%d %q %.200s", code, h.Get("Content-Type"), got)
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if len(v.asked) != 1 || !strings.HasSuffix(v.asked[0].path, "/models/gemini-2.5-flash-preview-tts:generateContent") {
		t.Fatalf("asked %+v", v.asked)
	}
}

// A realtime session of a model the user renamed names the vendor's own
// id, on /v1/realtime and in a page's call, whose voice was found by the
// name and lost once the name was the user's.
func TestRenamedRealtimeModelAskedByItsOwnID(t *testing.T) {
	u, _, ts := rtServe(t)
	for ref, id := range map[string]string{"oa/gpt-realtime": "talk", "plan/qwen-audio-3.0-realtime-plus": "chat"} {
		if _, _, err := provider.SetModelID(ref, id); err != nil {
			t.Fatal(err)
		}
	}
	for i, c := range []struct{ ref, own string }{{"oa/talk", "gpt-realtime"}, {"plan/chat", "qwen-audio-3.0-realtime-plus"}, {"oa/gpt-realtime", "gpt-realtime"}} {
		sock, resp, err := rtDial(t, ts, "/v1/realtime?model="+c.ref, nil)
		if err != nil {
			t.Fatalf("%s: %v %v", c.ref, err, resp)
		}
		if got := u.opened[i].URL.Query().Get("model"); got != c.own {
			t.Errorf("%s: the vendor was asked for %q, not %s", c.ref, got, c.own)
		}
		sock.Close(websocket.StatusNormalClosure, "")
		rtClosed(t, u)
	}
	r := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/a/x/_api/call", nil)
	to := callRealtimeTarget(r, "oa/talk")
	if to == nil || to.Model != "gpt-realtime" || to.Display != "oa/talk" || to.Protocol != callProtoOpenAIRealtime {
		t.Fatalf("a page's call asked for oa/talk goes to %+v", to)
	}
	// with none asked for, the one found is found under its new name too
	if to := callRealtimeTarget(r, ""); to == nil || to.Model == "talk" || to.Model == "chat" {
		t.Fatalf("a page's call goes to %+v", to)
	}
}
