package gateway

import (
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// dashScopeEmbeds stands in for Model Studio's host as Alibaba documents
// its multimodal embedding API (help.aliyun.com, "多模态向量", read
// 12-23): its OpenAI-compatible /embeddings turns such a model away. No
// real DashScope account was asked.
type dashScopeEmbeds struct {
	mu     sync.Mutex
	paths  []string
	bodies []string
	answer string
	status int
}

func (d *dashScopeEmbeds) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	d.mu.Lock()
	d.paths, d.bodies = append(d.paths, r.URL.Path), append(d.bodies, string(b))
	answer, status := d.answer, d.status
	d.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	switch {
	case r.Header.Get("Authorization") != "Bearer sk-key":
		w.WriteHeader(401)
		io.WriteString(w, `{"code":"InvalidApiKey","message":"Invalid API-key provided.","request_id":"1"}`)
	case r.URL.Path == provider.DashScopeEmbedPath:
		if status != 0 {
			w.WriteHeader(status)
		}
		io.WriteString(w, answer)
	case r.URL.Path == "/compatible-mode/v1/embeddings" && strings.Contains(string(b), `"text-embedding-v4"`):
		io.WriteString(w, `{"object":"list","data":[{"object":"embedding","index":0,"embedding":[9]}],"usage":{"prompt_tokens":1,"total_tokens":1}}`)
	default:
		w.WriteHeader(404)
		io.WriteString(w, `{"error":{"message":"The model does not support this API","code":"model_not_found"}}`)
	}
}

func (d *dashScopeEmbeds) last() (path, body string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.paths) == 0 {
		return "", ""
	}
	return d.paths[len(d.paths)-1], d.bodies[len(d.bodies)-1]
}

func dashScopeEmbedder(t *testing.T) (*Server, *dashScopeEmbeds) {
	t.Helper()
	fresh(t)
	d := &dashScopeEmbeds{}
	up := httptest.NewServer(d)
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "qwen-cn", Name: "Qwen (China)", Preset: "qwen-cn", Key: "sk-key",
		Chat: up.URL + "/compatible-mode/v1", Models: []string{"qwen3-vl-embedding", "qwen2.5-vl-embedding",
			"tongyi-embedding-vision-plus", "text-embedding-v4"}}); err != nil {
		t.Fatal(err)
	}
	return New(), d
}

// TJHHHH on Discord: Qwen's multimodal embedding models aren't on its
// OpenAI-compatible API, so /v1/embeddings asks DashScope's own and gives
// the vectors back as OpenAI's list, in the inputs' order.
func TestDashScopeMultimodalEmbeddings(t *testing.T) {
	s, d := dashScopeEmbedder(t)
	two := `{"output":{"embeddings":[{"index":1,"embedding":[0.5,-1],"type":"image"},{"index":0,"embedding":[0.25,2],"type":"text"}]},"usage":USAGE,"request_id":"r"}`
	for _, c := range []struct {
		name, model, usage string
		tokens             int
	}{
		{"text and image apart, a total", "qwen3-vl-embedding", `{"input_tokens":43,"image_tokens":1247,"total_tokens":1290}`, 1290},
		{"a total with the output in it", "tongyi-embedding-vision-plus", `{"input_tokens":100,"input_tokens_details":{"image_tokens":90,"text_tokens":10},"output_tokens":2,"total_tokens":102}`, 100},
		{"no total", "qwen3-vl-embedding", `{"input_tokens":10,"image_tokens":20}`, 30},
	} {
		t.Run(c.name, func(t *testing.T) {
			d.answer = strings.Replace(two, "USAGE", c.usage, 1)
			code, raw := postRetrieval(t, s, "/v1/embeddings", `{"model":"qwen-cn/`+c.model+`","input":["喜鹊",{"image":"https://example.com/a.png"}],"dimensions":256}`)
			if code != 200 {
				t.Fatalf("%d %s", code, raw)
			}
			path, body := d.last()
			if want := `{"input":{"contents":[{"text":"喜鹊"},{"image":"https://example.com/a.png"}]},"model":"` + c.model + `","parameters":{"dimension":256}}`; path != provider.DashScopeEmbedPath || body != want {
				t.Errorf("asked %s with %s\nwant %s", path, body, want)
			}
			var got struct {
				Object string
				Data   []struct {
					Object    string
					Index     int
					Embedding []float64
				}
				Usage struct {
					Prompt int `json:"prompt_tokens"`
					Total  int `json:"total_tokens"`
				}
			}
			if err := json.Unmarshal([]byte(raw), &got); err != nil {
				t.Fatal(err)
			}
			if got.Object != "list" || len(got.Data) != 2 || got.Data[0].Index != 0 || got.Data[0].Embedding[0] != 0.25 ||
				got.Data[1].Index != 1 || got.Data[1].Embedding[1] != -1 || got.Data[1].Object != "embedding" {
				t.Errorf("the list: %s", raw)
			}
			if got.Usage.Prompt != c.tokens || got.Usage.Total != c.tokens {
				t.Errorf("tokens %+v, want %d", got.Usage, c.tokens)
			}
		})
	}
}

// A text model stays on the OpenAI-compatible API, and base64 is OpenAI's
// little-endian float32s.
func TestDashScopeEmbeddingFormats(t *testing.T) {
	s, d := dashScopeEmbedder(t)
	if code, raw := postRetrieval(t, s, "/v1/embeddings", `{"model":"qwen-cn/text-embedding-v4","input":"hi"}`); code != 200 || !strings.Contains(raw, "[9]") {
		t.Fatalf("%d %s", code, raw)
	}
	if path, _ := d.last(); path != "/compatible-mode/v1/embeddings" {
		t.Errorf("text-embedding-v4 was asked at %s", path)
	}
	d.answer = `{"output":{"embeddings":[{"index":0,"embedding":[0.5,-2],"type":"text"}]},"usage":{"input_tokens":3,"total_tokens":3}}`
	code, raw := postRetrieval(t, s, "/v1/embeddings", `{"model":"qwen-cn/qwen3-vl-embedding","input":"hi","encoding_format":"base64"}`)
	var got struct {
		Data []struct{ Embedding string }
	}
	if code != 200 || json.Unmarshal([]byte(raw), &got) != nil || len(got.Data) != 1 {
		t.Fatalf("%d %s", code, raw)
	}
	b, err := base64.StdEncoding.DecodeString(got.Data[0].Embedding)
	if err != nil || len(b) != 8 || math.Float32frombits(binary.LittleEndian.Uint32(b[4:])) != -2 {
		t.Errorf("base64 %q: %v", got.Data[0].Embedding, err)
	}
	if _, body := d.last(); strings.Contains(body, "parameters") {
		t.Errorf("dimensions sent unasked: %s", body)
	}
}

// What can't be sent is said before anything is, and what comes back
// short, or as an error, is never handed on as vectors.
func TestDashScopeEmbeddingRefusals(t *testing.T) {
	s, d := dashScopeEmbedder(t)
	for _, c := range []struct{ body, says string }{
		{`"model":"qwen-cn/qwen3-vl-embedding","input":""`, "nothing to embed"},
		{`"model":"qwen-cn/qwen3-vl-embedding","input":[]`, "nothing to embed"},
		{`"model":"qwen-cn/qwen3-vl-embedding","input":[1,2]`, "is a string, or a list"},
		{`"model":"qwen-cn/qwen3-vl-embedding","input":[{"image_url":"x"}]`, "is a string, or a list"},
		{`"model":"qwen-cn/qwen3-vl-embedding"`, ""},
		{`"model":"qwen-cn/qwen3-vl-embedding","input":"a","dimensions":-1`, "positive whole number"},
		{`"model":"qwen-cn/qwen3-vl-embedding","input":"a","encoding_format":"int8"`, "isn't float or base64"},
		{`"model":"qwen-cn/qwen2.5-vl-embedding","input":["a","b"]`, "one input a request"},
	} {
		if code, raw := postRetrieval(t, s, "/v1/embeddings", `{`+c.body+`}`); code != 400 || !strings.Contains(raw, c.says) {
			t.Errorf("%s: %d %s, want 400 with %q", c.body, code, raw, c.says)
		}
	}
	if path, body := d.last(); path != "" {
		t.Errorf("a refused request was sent: %s %s", path, body)
	}
	for _, c := range []struct{ answer, says string }{
		{`{"output":{"embeddings":[{"index":0,"embedding":[1]}]}}`, "1 embeddings for 2 inputs"},
		{`{"output":{"embeddings":[{"index":0,"embedding":[1]},{"index":0,"embedding":[2]}]}}`, "2 embeddings for 2 inputs"},
		{`{"output":{"embeddings":[{"index":0,"embedding":[1]},{"index":2,"embedding":[2]}]}}`, "2 embeddings for 2 inputs"},
		{`{"code":"InvalidParameter","message":"url error"}`, "url error (InvalidParameter)"},
		{`{}`, "has no embedding"},
	} {
		d.answer = c.answer
		if code, raw := postRetrieval(t, s, "/v1/embeddings", `{"model":"qwen-cn/qwen3-vl-embedding","input":["a","b"]}`); code != 502 || !strings.Contains(raw, c.says) {
			t.Errorf("answered %s: %d %s, want 502 with %q", c.answer, code, raw, c.says)
		}
	}
	d.answer, d.status = `{"code":"InvalidParameter","message":"dimension 7 is not supported"}`, 400
	if code, raw := postRetrieval(t, s, "/v1/embeddings", `{"model":"qwen-cn/qwen3-vl-embedding","input":"a","dimensions":7}`); code != 400 || !strings.Contains(raw, "dimension 7 is not supported") {
		t.Errorf("DashScope's own refusal: %d %s", code, raw)
	}
}
