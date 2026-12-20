package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/catalog"

	"github.com/yetone/magpie/internal/provider"
)

// hydrogenBudgetRefused is Vertex AI's answer to Gemini 4 Hydrogen asked
// a thinkingBudget, as #9964 quotes it.
const hydrogenBudgetRefused = `{"error":{"code":400,"message":"Thinking budget is not supported for this model. Use thinking level instead.","status":"INVALID_ARGUMENT"}}`

// budgetCatalog holds the levels models.dev gives the models asked here, for
// Vertex AI (google) and a provider of the user's on its catalog
// (google-vertex).
const budgetCatalog = `{"google":{"models":{
	"gemini-4-hydrogen":{"id":"gemini-4-hydrogen","reasoning_options":[{"type":"effort","values":["low","medium","high","xhigh"]}]},
	"gemini-4-argon":{"id":"gemini-4-argon","reasoning_options":[{"type":"effort","values":["low","medium","high"]}]},
	"gemini-3.8-flash":{"id":"gemini-3.8-flash","reasoning_options":[{"type":"effort","values":["low","medium","high"]}]},
	"gemini-2.5-flash":{"id":"gemini-2.5-flash","reasoning_options":[{"type":"effort","values":["low","medium","high"]}]}}},
"google-vertex":{"models":{
	"gemini-4-hydrogen":{"id":"gemini-4-hydrogen","reasoning_options":[{"type":"effort","values":["low","medium","high","xhigh"]}]},
	"gemini-4-argon":{"id":"gemini-4-argon","reasoning_options":[{"type":"effort","values":["low","medium","high"]}]},
	"gemini-3.8-flash":{"id":"gemini-3.8-flash","reasoning_options":[{"type":"effort","values":["low","medium","high"]}]},
	"gemini-2.5-flash":{"id":"gemini-2.5-flash","reasoning_options":[{"type":"effort","values":["low","medium","high"]}]}}}}`

// budgetAsked is one request a Gemini upstream was sent.
type budgetAsked struct {
	model, path string
	body        map[string]any
}

// budgetUp is Vertex AI (with Google's token endpoint), Google AI
// Studio's generateContent and Gemini's OpenAI-compatible chat
// completions on one server. A Gemini 4, or a model in refusing, asked a
// thinking budget is a 400 as Vertex AI answers it; anything else is
// answered pong. Every request to a model is kept.
type budgetUp struct {
	mu       sync.Mutex
	asked    []budgetAsked
	refusing map[string]bool
}

func (u *budgetUp) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	if r.URL.Path == "/token" {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"access_token":"ya29.vertex-test","expires_in":3599,"scope":"https://www.googleapis.com/auth/cloud-platform","token_type":"Bearer"}`)
		return
	}
	var m map[string]any
	json.Unmarshal(b, &m)
	model, method := "", ""
	switch {
	case strings.HasSuffix(r.URL.Path, "/chat/completions"):
		model, _ = m["model"].(string)
	case strings.Contains(r.URL.Path, "/models/"):
		call := r.URL.Path[strings.LastIndex(r.URL.Path, "/models/")+len("/models/"):]
		model, method, _ = strings.Cut(call, ":")
	default:
		http.NotFound(w, r)
		return
	}
	u.mu.Lock()
	u.asked = append(u.asked, budgetAsked{model, r.URL.Path, m})
	refusing := u.refusing[model]
	u.mu.Unlock()
	if (strings.HasPrefix(model, "gemini-4") || refusing) && budgetNamed(string(b)) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		io.WriteString(w, hydrogenBudgetRefused)
		return
	}
	switch {
	case method == "":
		stream, _ := m["stream"].(bool)
		sigReply(w, stream, map[string]any{"role": "assistant", "content": "pong"}, "stop")
	case method == "generateContent":
		w.Header().Set("Content-Type", "application/json; charset=UTF-8")
		io.WriteString(w, vertexColours)
	default:
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, vertexPong)
	}
}

func (u *budgetUp) last(t *testing.T) budgetAsked {
	t.Helper()
	u.mu.Lock()
	defer u.mu.Unlock()
	if len(u.asked) == 0 {
		t.Fatal("the upstream was asked nothing")
	}
	return u.asked[len(u.asked)-1]
}

func (u *budgetUp) count() int {
	u.mu.Lock()
	defer u.mu.Unlock()
	return len(u.asked)
}

// budgetServe is a gateway with Google Vertex AI at project proj-1 and a
// provider of the user's on Gemini's API (gv, its models from
// google-vertex, #2083's setup) and on Gemini's OpenAI-compatible API
// (compat), all backed by u.
func budgetServe(t *testing.T, u *budgetUp) *Server {
	t.Helper()
	fresh(t)
	os.MkdirAll(filepath.Dir(catalog.CachePath()), 0o755)
	os.WriteFile(catalog.CachePath(), []byte(budgetCatalog), 0o644)
	catalog.Reset()
	t.Cleanup(catalog.Reset)
	up := httptest.NewServer(u)
	t.Cleanup(up.Close)
	t.Cleanup(provider.VertexForTest(up.URL, up.URL+"/token", up.URL+"/iam"))
	creds := filepath.Join(t.TempDir(), "application_default_credentials.json")
	os.WriteFile(creds, []byte(`{"type":"authorized_user","client_id":"test.apps.googleusercontent.com","client_secret":"test-secret","refresh_token":"1//test-refresh"}`), 0o600)
	models := []string{"gemini-4-hydrogen", "gemini-4-argon", "gemini-3.8-flash", "gemini-2.5-flash", "gemini-flash-latest", "gemini-helium"}
	for _, p := range []provider.Provider{
		{ID: "google-vertex", Name: "Google Vertex AI", Preset: provider.VertexPreset, Vertex: &provider.Vertex{Project: "proj-1", Credentials: creds}},
		{ID: "gv", Name: "Google", Key: "k", Catalog: "google-vertex", Gemini: up.URL + "/v1beta", Models: models},
		{ID: "gv2", Name: "Google 2", Key: "k", Catalog: "google-vertex", Gemini: up.URL + "/v1beta", Models: models},
		{ID: "compat", Name: "Gemini compat", Key: "k", Catalog: "google-vertex", Chat: up.URL + "/v1", Models: models},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	return New()
}

// agyHydrogen is Antigravity CLI's own request on a custom model of
// magpie's with no level of its own, caught from real agy 1.5.29 against a
// stub (testdata/agy-gemini4/hydrogen.json): thinkingBudget -1 with its
// thoughts asked for.
func agyHydrogen(t *testing.T) (path string, body []byte) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "agy-gemini4", "hydrogen.json"))
	if err != nil {
		t.Fatal(err)
	}
	var c struct {
		Path string          `json:"path"`
		Body json.RawMessage `json:"body"`
	}
	if err := json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	return c.Path, c.Body
}

// TomXPRIME and T_t__biu on X (#9964): Antigravity CLI on
// magpie/google-vertex/gemini-4-hydrogen was a 400 on every turn, "Thinking
// budget is not supported for this model. Use thinking level instead.":
// agy asks a custom model with no level at thinkingBudget -1, and a
// Gemini client's request went to Vertex AI as it came. It now goes with
// no budget and no level, the model's own choice, its thoughts still asked
// for; to Google AI Studio too.
func TestAgyGemini4BudgetAsLevel(t *testing.T) {
	u := &budgetUp{}
	s := budgetServe(t, u)
	path, body := agyHydrogen(t)
	if gemini4Config(body) != `{"maxOutputTokens":65536,"thinkingConfig":{"includeThoughts":true,"thinkingBudget":-1}}` {
		t.Fatalf("the fixture isn't agy's: %s", gemini4Config(body))
	}
	for _, prov := range []string{"google-vertex", "gv"} {
		at := strings.Replace(path, "/google-vertex/", "/"+prov+"/", 1)
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", at, strings.NewReader(string(body)))
		req.Header.Set("x-goog-api-key", TokenFor("agy"))
		req.Header.Set("User-Agent", "google-genai-sdk/1.82.0 gl-go/go1.28-20261207-RC00")
		s.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "pong") {
			t.Fatalf("%s: %d %s", prov, rec.Code, rec.Body)
		}
		a := u.last(t)
		if a.model != "gemini-4-hydrogen" {
			t.Fatalf("%s: asked %s", prov, a.model)
		}
		tc := gemini4Thinking(a.body)
		if len(tc) != 1 || tc["includeThoughts"] != true {
			t.Errorf("%s: thinkingConfig %v, want includeThoughts alone", prov, tc)
		}
	}
	if n := u.count(); n != 2 {
		t.Errorf("asked %d times, want once each: a budget went and was turned away", n)
	}
}

// Every route a client asks a Gemini 4 by, on Vertex AI and on Gemini's
// API: a budget a Gemini client names goes as the nearest of the model's
// levels (0 as its least, as a Gemini 4 can't stop thinking), a level it
// names beside one stands, and Chat, Responses and Messages are asked a
// level as before. Gemini 3 and 2.5 are sent the budget they were.
func TestGemini4BudgetAsLevel(t *testing.T) {
	u := &budgetUp{}
	s := budgetServe(t, u)
	native := func(prov, model, method, tc string) (string, string) {
		return "/v1beta/models/" + prov + "/" + model + ":" + method,
			`{"contents":[{"role":"user","parts":[{"text":"hi"}]}],"generationConfig":{"thinkingConfig":` + tc + `}}`
	}
	level := func(l string) map[string]any { return map[string]any{"thinkingLevel": l, "includeThoughts": true} }
	for _, prov := range []string{"google-vertex", "gv"} {
		for _, c := range []struct {
			name, path, body string
			want             map[string]any
		}{
			{"budget 0", "", `{"includeThoughts":true,"thinkingBudget":0}`, level("low")},
			{"budget 2000", "", `{"includeThoughts":true,"thinkingBudget":2000}`, level("low")},
			{"budget 8192", "", `{"includeThoughts":true,"thinkingBudget":8192}`, level("medium")},
			{"budget 20000", "", `{"includeThoughts":true,"thinkingBudget":20000}`, level("high")},
			{"budget 32768", "", `{"includeThoughts":true,"thinkingBudget":32768}`, level("xhigh")},
			{"level and budget", "", `{"includeThoughts":true,"thinkingLevel":"HIGH","thinkingBudget":1024}`, level("HIGH")},
			{"budget alone", "", `{"thinkingBudget":8192}`, map[string]any{"thinkingLevel": "medium"}},
			{"chat", "/v1/chat/completions", `{"model":"` + prov + `/gemini-4-hydrogen","stream":true,"reasoning_effort":"high","messages":[{"role":"user","content":"hi"}]}`, level("high")},
			{"responses", "/v1/responses", `{"model":"` + prov + `/gemini-4-hydrogen","stream":true,"reasoning":{"effort":"medium"},"input":"hi"}`, level("medium")},
			{"messages", "/v1/messages", `{"model":"` + prov + `/gemini-4-hydrogen","stream":true,"max_tokens":32000,"thinking":{"type":"enabled","budget_tokens":10000},"messages":[{"role":"user","content":"hi"}]}`, level("medium")},
		} {
			path, body := c.path, c.body
			if path == "" {
				path, body = native(prov, "gemini-4-hydrogen", "streamGenerateContent?alt=sse", c.body)
			}
			rec := httptest.NewRecorder()
			s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", path, strings.NewReader(body)))
			if rec.Code != http.StatusOK {
				t.Errorf("%s %s: %d %s", prov, c.name, rec.Code, rec.Body)
				continue
			}
			if got := gemini4Thinking(u.last(t).body); !sameThinking(got, c.want) {
				t.Errorf("%s %s: thinkingConfig %v, want %v", prov, c.name, got, c.want)
			}
		}
		// a model of fewer levels: its highest, and its least for 0
		for _, c := range []struct {
			model, method, tc string
			want              map[string]any
		}{
			{"gemini-4-argon", "streamGenerateContent?alt=sse", `{"thinkingBudget":32768}`, map[string]any{"thinkingLevel": "high"}},
			{"gemini-4-argon", "streamGenerateContent?alt=sse", `{"thinkingBudget":0}`, map[string]any{"thinkingLevel": "low"}},
			// Gemini 3 takes a budget and Gemini 2.5 nothing else: as sent
			{"gemini-3.8-flash", "streamGenerateContent?alt=sse", `{"includeThoughts":true,"thinkingBudget":-1}`, map[string]any{"includeThoughts": true, "thinkingBudget": float64(-1)}},
			{"gemini-3.8-flash", "streamGenerateContent?alt=sse", `{"thinkingBudget":2000}`, map[string]any{"thinkingBudget": float64(2000)}},
			{"gemini-2.5-flash", "streamGenerateContent?alt=sse", `{"thinkingBudget":1024}`, map[string]any{"thinkingBudget": float64(1024)}},
			{"gemini-2.5-flash", "streamGenerateContent?alt=sse", `{"includeThoughts":true,"thinkingBudget":-1}`, map[string]any{"includeThoughts": true, "thinkingBudget": float64(-1)}},
			// a whole generateContent: relayed to Vertex AI (VertexWholePath)
			{"gemini-4-argon", "generateContent", `{"thinkingBudget":0}`, map[string]any{"thinkingLevel": "low"}},
			{"gemini-2.5-flash", "generateContent", `{"thinkingBudget":1024}`, map[string]any{"thinkingBudget": float64(1024)}},
		} {
			if c.method == "generateContent" && prov != "google-vertex" {
				// to Gemini's API it is streamed and read whole, through
				// magpie's own thinkingConfig, which asks a Gemini 4 a
				// level already (#2083); below
				continue
			}
			path, body := native(prov, c.model, c.method, c.tc)
			rec := httptest.NewRecorder()
			s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", path, strings.NewReader(body)))
			if rec.Code != http.StatusOK {
				t.Errorf("%s %s %s: %d %s", prov, c.model, c.tc, rec.Code, rec.Body)
				continue
			}
			if got := gemini4Thinking(u.last(t).body); !sameThinking(got, c.want) {
				t.Errorf("%s %s %s: thinkingConfig %v, want %v", prov, c.model, c.tc, got, c.want)
			}
		}
	}
}

// A Gemini client's whole generateContent to Gemini's API is streamed
// and read whole, its thinkingConfig magpie's own: a Gemini 4 is sent no
// budget there either.
func TestGemini4WholeSentNoBudget(t *testing.T) {
	u := &budgetUp{}
	s := budgetServe(t, u)
	for _, tc := range []string{`{"thinkingBudget":0}`, `{"thinkingBudget":8192}`, `{"includeThoughts":true,"thinkingBudget":-1}`} {
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1beta/models/gv/gemini-4-argon:generateContent",
			strings.NewReader(`{"contents":[{"role":"user","parts":[{"text":"hi"}]}],"generationConfig":{"thinkingConfig":`+tc+`}}`)))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", tc, rec.Code, rec.Body)
		}
		if got := gemini4Thinking(u.last(t).body); got["thinkingBudget"] != nil {
			t.Errorf("%s: sent %v", tc, got)
		}
	}
}

// A Chat client's extra_body google thinking_config budget to a Gemini 4
// on Gemini's OpenAI-compatible API goes as its thinking_level, as it
// does to a relay (geminiLevelBody); a Gemini 3's goes as it came.
func TestGemini4CompatBudgetAsLevel(t *testing.T) {
	u := &budgetUp{}
	s := budgetServe(t, u)
	for _, c := range []struct {
		model string
		want  map[string]any
	}{
		{"gemini-4-hydrogen", map[string]any{"thinking_level": "low", "include_thoughts": true}},
		{"gemini-3.8-flash", map[string]any{"thinking_budget": float64(2000), "include_thoughts": true}},
	} {
		body := `{"model":"compat/` + c.model + `","messages":[{"role":"user","content":"hi"}],"extra_body":{"google":{"thinking_config":{"thinking_budget":2000,"include_thoughts":true}}}}`
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(body)))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", c.model, rec.Code, rec.Body)
		}
		eb, _ := u.last(t).body["extra_body"].(map[string]any)
		google, _ := eb["google"].(map[string]any)
		tc, _ := google["thinking_config"].(map[string]any)
		if !sameThinking(tc, c.want) {
			t.Errorf("%s: thinking_config %v, want %v", c.model, tc, c.want)
		}
	}
}

// A model whose id names no generation (an alias that is a Gemini 4 by
// now) turns a budget away: it is asked again at once, at a level, and
// its later requests are asked a level from the start.
func TestGeminiBudgetRefusedAskedALevel(t *testing.T) {
	u := &budgetUp{refusing: map[string]bool{"gemini-flash-latest": true}}
	s := budgetServe(t, u)
	ask := func(prov string) {
		t.Helper()
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1beta/models/"+prov+"/gemini-flash-latest:streamGenerateContent?alt=sse",
			strings.NewReader(`{"contents":[{"role":"user","parts":[{"text":"hi"}]}],"generationConfig":{"thinkingConfig":{"includeThoughts":true,"thinkingBudget":8192}}}`)))
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "pong") {
			t.Fatalf("%s: %d %s", prov, rec.Code, rec.Body)
		}
	}
	for _, prov := range []string{"gv", "google-vertex"} {
		before := u.count()
		ask(prov)
		if n := u.count() - before; n != 2 {
			t.Errorf("%s: asked %d times, want the budget turned away and a level after", prov, n)
		}
		if got, want := gemini4Thinking(u.last(t).body), map[string]any{"includeThoughts": true, "thinkingLevel": "medium"}; !sameThinking(got, want) {
			t.Errorf("%s: asked again with %v, want %v", prov, got, want)
		}
		before = u.count()
		ask(prov)
		if n := u.count() - before; n != 1 {
			t.Errorf("%s: the next request was asked %d times, want once at a level", prov, n)
		}
	}
}

// Translated Chat and Anthropic requests with an effort to a Gemini model
// whose id names no generation (gemini-helium) send thinkingBudget first;
// when the upstream refuses it with HTTP 400 (budgetRefusal), the translate
// path retries once with thinkingLevel and remembers it for later requests
// (#10778).
func TestTranslatedGeminiBudgetRefusedAskedALevel(t *testing.T) {
	u := &budgetUp{refusing: map[string]bool{"gemini-helium": true}}
	s := budgetServe(t, u)
	ask := func(path, body string) {
		t.Helper()
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", path, strings.NewReader(body)))
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "pong") {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body)
		}
	}
	// First translated Chat request to gv/gemini-helium hits 400 once, then retries with thinkingLevel: high.
	before := u.count()
	ask("/v1/chat/completions", `{"model":"gv/gemini-helium","stream":true,"reasoning_effort":"high","messages":[{"role":"user","content":"hi"}]}`)
	if n := u.count() - before; n != 2 {
		t.Errorf("chat first: asked %d times, want 2 (budget refused, then level)", n)
	}
	if got, want := gemini4Thinking(u.last(t).body), map[string]any{"includeThoughts": true, "thinkingLevel": "high"}; !sameThinking(got, want) {
		t.Errorf("chat retry: thinkingConfig %v, want %v", got, want)
	}
	// Next translated Anthropic request to the same provider/model sends thinkingLevel on the first try.
	before = u.count()
	ask("/v1/messages", `{"model":"gv/gemini-helium","stream":true,"max_tokens":32000,"thinking":{"type":"enabled","budget_tokens":10000},"messages":[{"role":"user","content":"hi"}]}`)
	if n := u.count() - before; n != 1 {
		t.Errorf("messages second: asked %d times, want 1 (remembered level)", n)
	}
	if got, want := gemini4Thinking(u.last(t).body), map[string]any{"includeThoughts": true, "thinkingLevel": "medium"}; !sameThinking(got, want) {
		t.Errorf("messages second: thinkingConfig %v, want %v", got, want)
	}
	// Fresh Gemini-protocol provider (gv2) starting from Anthropic Messages retries on 400 and remembers for Chat.
	before = u.count()
	ask("/v1/messages", `{"model":"gv2/gemini-helium","stream":true,"max_tokens":32000,"thinking":{"type":"enabled","budget_tokens":24000},"messages":[{"role":"user","content":"hi"}]}`)
	if n := u.count() - before; n != 2 {
		t.Errorf("gv2 messages first: asked %d times, want 2 (budget refused, then level)", n)
	}
	if got, want := gemini4Thinking(u.last(t).body), map[string]any{"includeThoughts": true, "thinkingLevel": "high"}; !sameThinking(got, want) {
		t.Errorf("gv2 messages retry: thinkingConfig %v, want %v", got, want)
	}
	before = u.count()
	ask("/v1/chat/completions", `{"model":"gv2/gemini-helium","stream":true,"reasoning_effort":"low","messages":[{"role":"user","content":"hi"}]}`)
	if n := u.count() - before; n != 1 {
		t.Errorf("gv2 chat second: asked %d times, want 1 (remembered level)", n)
	}
	if got, want := gemini4Thinking(u.last(t).body), map[string]any{"includeThoughts": true, "thinkingLevel": "low"}; !sameThinking(got, want) {
		t.Errorf("gv2 chat second: thinkingConfig %v, want %v", got, want)
	}
}

func gemini4Thinking(body map[string]any) map[string]any {
	gen, _ := body["generationConfig"].(map[string]any)
	tc, _ := gen["thinkingConfig"].(map[string]any)
	return tc
}

func gemini4Config(body []byte) string {
	var b map[string]any
	json.Unmarshal(body, &b)
	out, _ := json.Marshal(b["generationConfig"])
	return string(out)
}

func sameThinking(got, want map[string]any) bool {
	g, _ := json.Marshal(got)
	w, _ := json.Marshal(want)
	return string(g) == string(w)
}

// CodeAssist envelope (used by @ai-sdk/google plugins such as gcp-ai) also
// rewrites thinkingBudget to thinkingLevel for Gemini 4+ or a refused model.
func TestGeminiBudgetAsLevelCodeAssist(t *testing.T) {
	p := provider.Provider{ID: "gcp-ai"}
	in := []byte(`{"model":"gemini-helium","request":{"contents":[{"role":"user","parts":[{"text":"hi"}]}],"generationConfig":{"thinkingConfig":{"includeThoughts":true,"thinkingBudget":4096}}}}`)
	out := geminiBudgetAsLevel(p, provider.CodeAssist, "gemini-helium", "gemini-helium", in, true)
	if gjson.GetBytes(out, "request.generationConfig.thinkingConfig.thinkingBudget").Exists() {
		t.Fatalf("thinkingBudget kept in CodeAssist envelope: %s", out)
	}
	if got := gjson.GetBytes(out, "request.generationConfig.thinkingConfig.thinkingLevel").String(); got != "low" {
		t.Fatalf("thinkingLevel = %q, want low (%s)", got, out)
	}
}
