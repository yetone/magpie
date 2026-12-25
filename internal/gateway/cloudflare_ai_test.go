package gateway

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// cloudflareChatUp is Workers AI's account "acc7": its model list, and its
// OpenAI-compatible chat, which answers with a tool call and what the
// request used.
type cloudflareChatUp struct {
	mu    sync.Mutex
	paths []string
	got   []map[string]any
}

func (u *cloudflareChatUp) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	var q map[string]any
	json.Unmarshal(b, &q)
	w.Header().Set("Content-Type", "application/json")
	switch r.URL.Path {
	case "/client/v4/accounts":
		io.WriteString(w, `{"success":true,"result":[{"id":"acc7","name":"me"}]}`)
		return
	case "/client/v4/accounts/acc7/ai/models/search":
		// as Cloudflare's docs have them
		io.WriteString(w, `{"success":true,"errors":[],"messages":[],"result":[
			{"name":"@cf/zai-org/glm-5.3","task":{"name":"Text Generation"},"created_at":"2026-08-14 00:00:00.000","properties":[{"property_id":"context_window","value":"1048576"},{"property_id":"reasoning","value":"true"},{"property_id":"reasoning_effort","value":{"supported_efforts":["max","high","low"],"default_effort":"high","mandatory":true}}]},
			{"name":"@cf/meta/llama-3.3-70b-instruct-fp8-fast","task":{"name":"Text Generation"},"created_at":"2024-12-06 00:00:00.000","properties":[{"property_id":"context_window","value":"24000"}]},
			{"name":"@cf/cloudflare/clef-2","task":{"name":"Text Generation"},"created_at":"2026-12-11 00:00:00.000","properties":[{"property_id":"context_window","value":"65536"},{"property_id":"vision","value":"true"}]},
			{"name":"@cf/cloudflare/clef-omni","task":{"name":"Text Generation"},"created_at":"2026-10-09 00:00:00.000","properties":[{"property_id":"context_window","value":"64000"},{"property_id":"vision","value":"true"}]},
			{"name":"@cf/baai/bge-m3","task":{"name":"Text Embeddings"},"created_at":"2024-05-22 19:27:09.781","properties":[{"property_id":"context_window","value":"60000"}]},
			{"name":"@cf/google/embeddinggemma-2","task":{"name":"Multimodal Embeddings"},"created_at":"2026-10-08 12:39:40.122","properties":[{"property_id":"context_window","value":"8192"}]}]}`)
		return
	}
	u.mu.Lock()
	u.paths, u.got = append(u.paths, r.URL.Path), append(u.got, q)
	u.mu.Unlock()
	if r.Header.Get("Authorization") == "Bearer k" {
		switch r.URL.Path {
		case "/client/v4/accounts/acc7/ai/v1/embeddings":
			io.WriteString(w, `{"object":"list","data":[{"object":"embedding","embedding":[0.5,-0.25],"index":0}],"model":"@cf/baai/bge-m3","usage":{"prompt_tokens":3,"total_tokens":3}}`)
			return
		case "/client/v4/accounts/acc7/ai/run": // Jev's run, as #5732 has it
			io.WriteString(w, `{"result":{"state":"Completed","result":{"model":"jev-1.13.0","answers":{"ok":{"type":"noul","noul":0.72}},"usage":{"input_tokens":278,"output_tokens":20}}},"success":true,"errors":[],"messages":[]}`)
			return
		case "/client/v4/accounts/acc7/ai/run/@cf/cloudflare/clef-2", "/client/v4/accounts/acc7/ai/run/@cf/cloudflare/clef-omni":
			io.WriteString(w, `{"result":{"model":"clef","answers":{"ok":{"type":"noul","noul":0.9}},"usage":{"input_tokens":146,"output_tokens":0}},"success":true,"errors":[],"messages":[]}`)
			return
		}
	}
	if r.URL.Path != "/client/v4/accounts/acc7/ai/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer k" {
		w.WriteHeader(404)
		return
	}
	if q["stream"] != true {
		io.WriteString(w, `{"id":"c","object":"chat.completion","model":"m","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":9,"completion_tokens":4,"total_tokens":13}}`)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	for _, c := range []string{
		`{"id":"c","object":"chat.completion.chunk","model":"m","choices":[{"index":0,"delta":{"role":"assistant","content":"looking"},"finish_reason":null}]}`,
		`{"id":"c","object":"chat.completion.chunk","model":"m","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"read","arguments":"{\"path\":"}}]},"finish_reason":null}]}`,
		`{"id":"c","object":"chat.completion.chunk","model":"m","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"\"a.go\"}"}}]},"finish_reason":null}]}`,
		`{"id":"c","object":"chat.completion.chunk","model":"m","choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}`,
		`{"id":"c","object":"chat.completion.chunk","model":"m","choices":[],"usage":{"prompt_tokens":1234,"completion_tokens":56,"total_tokens":1290,"prompt_tokens_details":{"cached_tokens":1000}}}`,
	} {
		io.WriteString(w, "data: "+c+"\n\n")
	}
	io.WriteString(w, "data: [DONE]\n\n")
}

func (u *cloudflareChatUp) last(t *testing.T) map[string]any {
	t.Helper()
	u.mu.Lock()
	defer u.mu.Unlock()
	if len(u.got) == 0 {
		t.Fatal("Workers AI was asked nothing")
	}
	return u.got[len(u.got)-1]
}

func cloudflareAI(t *testing.T) (*cloudflareChatUp, *Server) {
	t.Helper()
	fresh(t)
	u := &cloudflareChatUp{}
	up := httptest.NewServer(u)
	t.Cleanup(up.Close)
	p, err := provider.FromPreset(provider.CloudflarePreset)
	if err != nil {
		t.Fatal(err)
	}
	p.Key, p.Decide = "k", up.URL+"/client/v4"
	p.Chat = up.URL + "/client/v4/accounts/{account_id}/ai/v1"
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	saved, err := provider.Find(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := saved.Fetch(context.Background()); err != nil {
		t.Fatal(err)
	}
	return u, New()
}

// Workers AI's chat models answer every agent (rigentei on X): a streamed
// turn on each API goes to the account's OpenAI-compatible address, asks
// for its usage, and its tool call and tokens come back in the agent's
// own words.
func TestCloudflareChat(t *testing.T) {
	u, s := cloudflareAI(t)
	const model = "cloudflare-jev/@cf/zai-org/glm-5.3"
	for path, c := range map[string]struct{ body, tool, in string }{
		"/v1/chat/completions": {`{"model":"` + model + `","stream":true,"stream_options":{"include_usage":true},"reasoning_effort":"max","messages":[{"role":"user","content":"hi"}],"tools":[{"type":"function","function":{"name":"read","parameters":{"type":"object","properties":{"path":{"type":"string"}}}}}]}`,
			`"name":"read"`, `"prompt_tokens":1234`},
		"/v1/responses": {`{"model":"` + model + `","stream":true,"reasoning":{"effort":"max"},"input":[{"type":"message","role":"user","content":[{"type":"input_text","text":"hi"}]}],"tools":[{"type":"function","name":"read","parameters":{"type":"object","properties":{"path":{"type":"string"}}}}]}`,
			`"name":"read"`, `"input_tokens":1234`},
		"/v1/messages": {`{"model":"` + model + `","stream":true,"max_tokens":9000,"output_config":{"effort":"max"},"thinking":{"type":"adaptive"},"messages":[{"role":"user","content":"hi"}],"tools":[{"name":"read","input_schema":{"type":"object","properties":{"path":{"type":"string"}}}}]}`,
			`"name":"read"`, `"cache_read_input_tokens":1000`},
	} {
		code, out := sendTo(s, path, c.body)
		if code != 200 || !strings.Contains(out, c.tool) || !strings.Contains(out, "a.go") || !strings.Contains(out, c.in) {
			t.Errorf("%s: %d %s", path, code, out)
		}
		q := u.last(t)
		so, _ := q["stream_options"].(map[string]any)
		if q["model"] != "@cf/zai-org/glm-5.3" || so["include_usage"] != true || q["reasoning_effort"] != "max" || q["tools"] == nil {
			t.Errorf("%s: Workers AI was asked %v", path, q)
		}
		// its page names no short reply for this model: none is filled in
		// on the API it was asked on
		if path == "/v1/chat/completions" && q["max_tokens"] != nil {
			t.Errorf("a limit nobody asked for: %v", q["max_tokens"])
		}
	}
}

// Workers AI's older models give 256 tokens to a request that names no
// limit, or names it max_completion_tokens, which their page doesn't have:
// they are asked for what their window has room for. A limit the client
// named is kept.
func TestCloudflareShortReplies(t *testing.T) {
	u, s := cloudflareAI(t)
	const model = "cloudflare-jev/@cf/meta/llama-3.3-70b-instruct-fp8-fast"
	ask := func(path, body string) float64 {
		t.Helper()
		if code, out := sendTo(s, path, body); code != 200 {
			t.Fatalf("%s: %d %s", path, code, out)
		}
		q := u.last(t)
		if q["max_completion_tokens"] != nil {
			t.Errorf("%s: asked with max_completion_tokens: %v", path, q)
		}
		n, _ := q["max_tokens"].(float64)
		return n
	}
	chat := func(words, more string) string {
		return `{"model":"` + model + `","messages":[{"role":"user","content":"` + words + `"}]` + more + `}`
	}
	resp := func(words string) string {
		return `{"model":"` + model + `","input":"` + words + `"}`
	}
	for path, body := range map[string]string{"/v1/chat/completions": chat("hi", ""), "/v1/responses": resp("hi")} {
		if n := ask(path, body); n < 20000 || n > 23000 {
			t.Errorf("%s: asked for %v of a window of 24000", path, n)
		}
	}
	// most of the window taken: what is left, not the whole of it
	long := strings.Repeat("word ", 14000)
	for path, body := range map[string]string{"/v1/chat/completions": chat(long, ""), "/v1/responses": resp(long)} {
		if n := ask(path, body); n < 256 || n > 8000 {
			t.Errorf("%s: asked for %v after a long prompt", path, n)
		}
	}
	if n := ask("/v1/chat/completions", chat("hi", `,"max_tokens":300`)); n != 300 {
		t.Errorf("a limit the client named: %v", n)
	}
	if n := ask("/v1/chat/completions", chat("hi", `,"max_completion_tokens":301`)); n != 301 {
		t.Errorf("a limit named OpenAI's way: %v", n)
	}
	// another vendor's: the body it came with
	p := provider.Provider{ID: "relay", Name: "Relay", Key: "k", Chat: "http://relay.example.com/v1"}
	body := []byte(`{"model":"@cf/meta/llama-3.3-70b-instruct-fp8-fast","max_completion_tokens":301}`)
	if got := deepseekTokenField(p, provider.Chat, body); string(got) != string(body) || shortByDefault(p, "@cf/meta/llama-3.3-70b-instruct-fp8-fast") {
		t.Errorf("another vendor's request: %s", got)
	}
}

// Clef 2 and Clef Omni answer on the same key as Clef (rigentei on X),
// each at its own run and by its own name, and Jev's run comes out of the
// wrapper Workers AI puts it in (#5732). Clef Omni hears; Clef 2 doesn't,
// and is asked nothing.
func TestCloudflareDeciders(t *testing.T) {
	u, s := cloudflareAI(t)
	ask := func(model, more string) (int, string, string, map[string]any) {
		t.Helper()
		u.mu.Lock()
		u.paths, u.got = nil, nil
		u.mu.Unlock()
		code, out := sendTo(s, "/v1/systemone", `{"model":"cloudflare-jev/`+model+`","state":"a build log"`+more+`,"questions":{"ok":{"type":"noul","instructions":"Did it pass?"}}}`)
		u.mu.Lock()
		defer u.mu.Unlock()
		if len(u.paths) == 0 {
			return code, out, "", nil
		}
		return code, out, u.paths[0], u.got[0]
	}
	const sound = `,"audio":["data:audio/wav;base64,UklGRg=="]`
	for _, c := range []struct{ model, more, path, named, want string }{
		{"@cf/cloudflare/clef-2", "", "/client/v4/accounts/acc7/ai/run/@cf/cloudflare/clef-2", "clef-2", `"noul":0.9`},
		{"@cf/cloudflare/clef-omni", sound, "/client/v4/accounts/acc7/ai/run/@cf/cloudflare/clef-omni", "clef-omni", `"noul":0.9`},
		{"typesafe/jev", "", "/client/v4/accounts/acc7/ai/run", "typesafe/jev", `"noul":0.72`},
	} {
		code, out, path, q := ask(c.model, c.more)
		if code != 200 || path != c.path || q["model"] != c.named || (c.more != "") != (q["audio"] != nil) {
			t.Errorf("%s: %d, asked %s with %v", c.model, code, path, q)
		}
		var a struct {
			Answers map[string]struct{ Type string }
		}
		if json.Unmarshal([]byte(out), &a) != nil || a.Answers["ok"].Type != "noul" || !strings.Contains(out, c.want) {
			t.Errorf("%s answered %s", c.model, out)
		}
	}
	if code, out, path, _ := ask("@cf/cloudflare/clef-2", sound); code != 400 || path != "" || !strings.Contains(out, "Clef Omni") {
		t.Errorf("a Clef that can't hear was asked %s: %d %s", path, code, out)
	}
}

// A Clef's name is part of the address it is asked at, and System One's
// request goes there as the caller wrote it: a name that goes on past a
// Clef's, to another part of Cloudflare's API, is asked nowhere.
func TestCloudflareClefStaysAtItsRun(t *testing.T) {
	u, s := cloudflareAI(t)
	p, err := provider.Find("cloudflare-jev")
	if err != nil {
		t.Fatal(err)
	}
	const clef = provider.CloudflareClefModel
	for _, model := range []string{
		clef + "-x/../../../../../workers/scripts/mine",
		clef + "-x/%2e%2e/%2e%2e/@cf/openai/gpt-oss-120b",
		clef + "-2?to=1",
		clef + "-2#part",
		clef + `-2\..\..`,
		clef + "-2/more",
		clef + "-",
	} {
		u.mu.Lock()
		u.paths, u.got = nil, nil
		u.mu.Unlock()
		for _, id := range []string{"cloudflare-jev/" + model, model} {
			b, _ := json.Marshal(map[string]any{"model": id, "state": "a build log",
				"questions": map[string]any{"ok": map[string]any{"type": "noul", "instructions": "Did it pass?"}}})
			code, out := sendTo(s, "/v1/systemone", string(b))
			u.mu.Lock()
			if code < 400 || code >= 500 || len(u.paths) != 0 {
				t.Errorf("%s: %d %s, asked %v", id, code, out, u.paths)
			}
			u.mu.Unlock()
		}
		if at, err := p.DecideModelURL(context.Background(), model); err != nil || !strings.HasSuffix(at, "/accounts/acc7/ai/run") {
			t.Errorf("%s is asked at %s %v", model, at, err)
		}
	}
}

// Workers AI's embedding models are served on /v1/embeddings and listed
// there alone, no agent's chat models among them (rigentei on X).
func TestCloudflareEmbeddings(t *testing.T) {
	u, s := cloudflareAI(t)
	code, out := sendTo(s, "/v1/embeddings", `{"model":"cloudflare-jev/@cf/baai/bge-m3","input":["hello"]}`)
	if code != 200 || !strings.Contains(out, `"embedding":[0.5,-0.25]`) {
		t.Fatalf("%d %s", code, out)
	}
	q := u.last(t)
	u.mu.Lock()
	path := u.paths[len(u.paths)-1]
	u.mu.Unlock()
	if path != "/client/v4/accounts/acc7/ai/v1/embeddings" || q["model"] != "@cf/baai/bge-m3" {
		t.Errorf("asked %s with %v", path, q)
	}
	var ids []string
	for _, m := range EmbeddingModelsFor("codex") {
		ids = append(ids, m.ID)
	}
	if got := strings.Join(ids, " "); got != "cloudflare-jev/@cf/google/embeddinggemma-2 cloudflare-jev/@cf/baai/bge-m3" {
		t.Errorf("embedding models: %s", got)
	}
	for _, e := range provider.Served() {
		if strings.Contains(e.Model, "bge") || strings.Contains(e.Model, "embedding") {
			t.Errorf("%s is offered to chat with", e.Model)
		}
	}
}
