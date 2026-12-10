package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// 南京最清纯 on Discord: Qwen (China)'s embedding models couldn't be
// ticked in its editor. They are served with nothing ticked: a provider's
// embedding, rerank and audio models all start ticked, each listed where a
// client looks for its kind and served by its id. One the user unticks
// (provider.HiddenAPIModels) leaves those lists and Speech's Automatic,
// as an unticked image model leaves Images', and a request that names it
// is still served.
func TestUntickedAPIModelsLeaveTheListsOnly(t *testing.T) {
	fresh(t)
	// DashScope's compatible-mode /models with the reporter's ids
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/embeddings") {
			io.WriteString(w, `{"object":"list","data":[{"object":"embedding","index":0,"embedding":[0.5,0.25]}],"model":"qwen3.7-text-embedding-flash","usage":{"prompt_tokens":1,"total_tokens":1}}`)
			return
		}
		io.WriteString(w, `{"object":"list","data":[`+
			`{"id":"qwen3.7-max","object":"model"},`+
			`{"id":"qwen3.7-text-embedding-flash","object":"model"},`+
			`{"id":"qwen3.7-text-embedding","object":"model"},`+
			`{"id":"qwen3-tts-flash","object":"model"},`+
			`{"id":"qwen3-tts-flash-realtime","object":"model"}]}`)
	}))
	defer up.Close()
	p := saveFetched(t, provider.Provider{ID: "qw", Name: "Qwen relay", Chat: up.URL + "/v1", Key: "k", Models: []string{"qwen3.7-max"}})
	s := New()

	list := func(kind string) []string {
		t.Helper()
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, httptest.NewRequest("GET", "/v1/models?kind="+kind, nil))
		var got struct {
			Data []struct {
				ID string `json:"id"`
			} `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != 200 {
			t.Fatalf("?kind=%s: %d %s", kind, w.Code, w.Body)
		}
		var ids []string
		for _, m := range got.Data {
			ids = append(ids, m.ID)
		}
		return ids
	}
	embed := func() {
		t.Helper()
		if code, raw := postRetrieval(t, s, "/v1/embeddings", `{"model":"qw/qwen3.7-text-embedding-flash","input":"hi"}`); code != 200 || !strings.Contains(raw, `[0.5,0.25]`) {
			t.Fatalf("embeddings: %d %s", code, raw)
		}
	}

	// nothing ticked by hand: every one listed and served
	if got := strings.Join(list("embedding"), " "); got != "qw/qwen3.7-text-embedding-flash qw/qwen3.7-text-embedding" {
		t.Fatalf("?kind=embedding: %s", got)
	}
	if got := strings.Join(list("speech"), " "); got != "qw/qwen3-tts-flash qw/qwen3-tts-flash-realtime" {
		t.Fatalf("?kind=speech: %s", got)
	}
	if got := FirstServing(catalog.ServesSpeech); got != "qw/qwen3-tts-flash" {
		t.Fatalf("Speech's Automatic: %q", got)
	}
	embed()

	p.HiddenAPIModels = []string{"qwen3.7-text-embedding-flash", "qwen3-tts-flash"}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(list("embedding"), " "); got != "qw/qwen3.7-text-embedding" {
		t.Fatalf("?kind=embedding with flash unticked: %s", got)
	}
	if got := strings.Join(list("speech"), " "); got != "qw/qwen3-tts-flash-realtime" {
		t.Fatalf("?kind=speech with qwen3-tts-flash unticked: %s", got)
	}
	if got := FirstServing(catalog.ServesSpeech); got != "qw/qwen3-tts-flash-realtime" {
		t.Fatalf("Speech's Automatic took the unticked one: %q", got)
	}
	// named, it is still served
	embed()
}
