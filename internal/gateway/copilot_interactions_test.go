package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// wv4kvKSQAWfm4Nq on X: magpie took a Copilot Gemini model's request on the
// Interactions route and sent it to Copilot's /chat/completions, where the
// Copilot CLI (1.0.129, behind its GEMINI_INTERACTIONS_API experiment) asks
// a model that lists "/interactions" on Copilot's /interactions.

// copilotIxModels is Copilot's list with one Gemini model served on the
// Interactions API and one on chat completions alone.
const copilotIxModels = `{"data":[
  {"id":"gemini-3.8-flash","name":"Gemini 3.8 Flash","model_picker_enabled":true,"policy":{"state":"enabled"},"supported_endpoints":["/chat/completions","/interactions"],"capabilities":{"type":"chat"}},
  {"id":"gemini-3.5-pro","name":"Gemini 3.5 Pro","model_picker_enabled":true,"policy":{"state":"enabled"},"supported_endpoints":["/chat/completions"],"capabilities":{"type":"chat"}}]}`

// copilotIxUp is a fake Copilot API: its /interactions answers ix (an
// Interactions stream) or refuses with status, its /chat/completions a
// one-word reply.
type copilotIxUp struct {
	mu      sync.Mutex
	ix      string
	refuse  int
	paths   []string
	bodies  [][]byte
	headers []http.Header
}

func (u *copilotIxUp) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/models" {
		io.WriteString(w, copilotIxModels)
		return
	}
	b, _ := io.ReadAll(r.Body)
	u.mu.Lock()
	u.paths = append(u.paths, r.URL.Path)
	u.bodies = append(u.bodies, b)
	u.headers = append(u.headers, r.Header.Clone())
	u.mu.Unlock()
	switch r.URL.Path {
	case "/interactions":
		if u.refuse != 0 {
			w.WriteHeader(u.refuse)
			io.WriteString(w, `{"error":{"message":"not here","code":"not_found"}}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, u.ix)
	case "/chat/completions":
		if gjson.GetBytes(b, "stream").Bool() {
			w.Header().Set("Content-Type", "text/event-stream")
			io.WriteString(w, `data: {"id":"c1","model":"m","choices":[{"index":0,"delta":{"role":"assistant","content":"from chat"}}]}`+"\n\n"+
				`data: {"id":"c1","model":"m","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":2,"total_tokens":5}}`+"\n\n"+
				"data: [DONE]\n\n")
			return
		}
		io.WriteString(w, `{"id":"c1","model":"m","choices":[{"index":0,"message":{"role":"assistant","content":"from chat"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":2}}`)
	default:
		http.NotFound(w, r)
	}
}

func (u *copilotIxUp) asked() []string {
	u.mu.Lock()
	defer u.mu.Unlock()
	return slices.Clone(u.paths)
}

func copilotIx(t *testing.T, u *copilotIxUp) *Server {
	t.Helper()
	provider.ForgetCopilotForTest()
	t.Cleanup(provider.ForgetCopilotForTest)
	copilotFake(t, "gho_copilot_ix", u.ServeHTTP)
	s := New()
	// the model list, as the account's first request reads it
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/v1/models", nil))
	return s
}

// ixAs is an Interactions fixture asked of model.
func ixAs(t *testing.T, name, model string) string {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(ixFixture(t, name)), &m); err != nil {
		t.Fatal(err)
	}
	m["model"] = model
	b, _ := json.Marshal(m)
	return string(b)
}

func lastIxCall(t *testing.T, s *Server) Call {
	t.Helper()
	calls := s.Recent()
	if len(calls) == 0 {
		t.Fatal("no call recorded")
	}
	for _, c := range calls {
		if c.Kind == "" && strings.Contains(c.Model, "gemini") {
			return c
		}
	}
	return calls[0]
}

// A model that lists /interactions is asked there, as the Copilot CLI asks
// it: the body as Interactions, signed with the headers Copilot's chat
// completions get, and the stream comes back as Copilot streamed it, with
// its usage booked.
func TestCopilotInteractionsGoesThere(t *testing.T) {
	u := &copilotIxUp{ix: ixFixture(t, "text.sse")}
	s := copilotIx(t, u)
	w := ixPost(t, s.Handler(), "", ixAs(t, "text.req.json", "copilot/gemini-3.8-flash"))
	if w.Code != 200 {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	if got := u.asked(); !reflect.DeepEqual(got, []string{"/interactions"}) {
		t.Fatalf("Copilot was asked %v, want /interactions", got)
	}
	got, want := asCopilotShape(ixShape(t, w.Body.String())), ixShape(t, ixFixture(t, "text.sse"))
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("stream\n%s\nwant Copilot's\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	sent := gjson.ParseBytes(u.bodies[0])
	if sent.Get("model").String() != "gemini-3.8-flash" || !sent.Get("stream").Bool() || sent.Get("store").Exists() ||
		sent.Get("input.0.type").String() != "user_input" || sent.Get("input.0.content.0.text").String() != "Reply with exactly one word: hello" ||
		sent.Get("generation_config.max_output_tokens").Int() != 2048 || sent.Get("generation_config.thinking_level").String() != "low" {
		t.Errorf("Copilot was sent %s", u.bodies[0])
	}
	h := u.headers[0]
	if h.Get("Accept") != "*/*" || h.Get("Authorization") != "Bearer sess" || h.Get("X-Initiator") != "user" ||
		h.Get("Copilot-Integration-Id") == "" || h.Get("Openai-Intent") == "" || h.Get("Content-Type") != "application/json" {
		t.Errorf("headers %v", h)
	}
	c := lastIxCall(t, s)
	if c.To != ixProto || c.Usage.Input != 8 || c.Usage.Output != 1 {
		t.Errorf("call to %q, usage %+v; want interactions, 8 in, 1 out", c.To, c.Usage)
	}

	// the headers are the ones chat completions get, Accept aside
	ws := ixPost(t, s.Handler(), "", ixAs(t, "text.req.json", "copilot/gemini-3.5-pro"))
	if ws.Code != 200 || len(u.headers) != 2 || u.paths[1] != "/chat/completions" {
		t.Fatalf("on chat: %d %v %s", ws.Code, u.paths, ws.Body.String())
	}
	names := func(h http.Header) []string {
		var out []string
		for k := range h {
			if k != "Accept" && k != "Content-Length" && k != "Accept-Encoding" {
				out = append(out, k)
			}
		}
		sort.Strings(out)
		return out
	}
	if a, b := names(u.headers[0]), names(u.headers[1]); !reflect.DeepEqual(a, b) {
		t.Errorf("/interactions headers %v\nchat's %v", a, b)
	}
	for _, k := range names(u.headers[0]) {
		if k != "X-Request-Id" && k != "X-Interaction-Id" && k != "Vscode-Sessionid" && u.headers[0].Get(k) != u.headers[1].Get(k) {
			t.Errorf("%s: %q on /interactions, %q on chat", k, u.headers[0].Get(k), u.headers[1].Get(k))
		}
	}
}

// A client that doesn't stream gets the interaction whole, its usage
// booked; Copilot is asked the stream, as the CLI always asks it.
func TestCopilotInteractionsWhole(t *testing.T) {
	u := &copilotIxUp{ix: ixFixture(t, "text.sse")}
	s := copilotIx(t, u)
	var m map[string]any
	json.Unmarshal([]byte(ixAs(t, "text.req.json", "copilot/gemini-3.8-flash")), &m)
	delete(m, "stream")
	b, _ := json.Marshal(m)
	w := ixPost(t, s.Handler(), "", string(b))
	if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("%d %q: %s", w.Code, w.Header().Get("Content-Type"), w.Body.String())
	}
	if got := u.asked(); !reflect.DeepEqual(got, []string{"/interactions"}) || !gjson.GetBytes(u.bodies[0], "stream").Bool() {
		t.Fatalf("Copilot was asked %v: %s", got, u.bodies)
	}
	r := gjson.Parse(w.Body.String())
	if r.Get("status").String() != "completed" || !strings.Contains(w.Body.String(), `"hello"`) ||
		r.Get("usage.total_input_tokens").Int() != 8 || r.Get("usage.total_output_tokens").Int() != 1 {
		t.Errorf("interaction %s", w.Body.String())
	}
	if c := lastIxCall(t, s); c.To != ixProto || c.Usage.Input != 8 || c.Usage.Output != 1 {
		t.Errorf("call to %q, usage %+v", c.To, c.Usage)
	}
}

// OpenCode's tool round trip on Copilot: the call comes back with its id,
// arguments and signature; the next turn's thought, call and result go to
// Copilot as the steps OpenCode sent, its initiator the agent.
func TestCopilotInteractionsToolRoundTrip(t *testing.T) {
	u := &copilotIxUp{ix: ixFixture(t, "tool1.sse")}
	s := copilotIx(t, u)
	w := ixPost(t, s.Handler(), "", ixAs(t, "tool1.req.json", "copilot/gemini-3.8-flash"))
	if w.Code != 200 {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	got, want := asCopilotShape(ixShape(t, w.Body.String())), ixShape(t, ixFixture(t, "tool1.sse"))
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("stream\n%s\nwant Copilot's\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if !strings.Contains(w.Body.String(), `"city\":\"Paris\"`) && !strings.Contains(w.Body.String(), `"city":"Paris"`) {
		t.Errorf("the call's arguments are lost: %s", w.Body.String())
	}
	sent := gjson.ParseBytes(u.bodies[0])
	if sent.Get("system_instruction").String() != "Use get_weather for weather questions. Answer concisely after receiving the result." ||
		sent.Get("tools.0.name").String() != "get_weather" || sent.Get("tools.0.type").String() != "function" ||
		sent.Get("generation_config.thinking_summaries").String() != "auto" ||
		sent.Get("generation_config.tool_choice.allowed_tools.mode").String() != "any" {
		t.Errorf("Copilot was sent %s", u.bodies[0])
	}

	u.ix = ixFixture(t, "tool2.sse")
	w = ixPost(t, s.Handler(), "", ixAs(t, "tool2.req.json", "copilot/gemini-3.8-flash"))
	if w.Code != 200 {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	got, want = asCopilotShape(ixShape(t, w.Body.String())), ixShape(t, ixFixture(t, "tool2.sse"))
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("stream\n%s\nwant Copilot's\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	var steps []string
	for _, st := range gjson.GetBytes(u.bodies[1], "input").Array() {
		steps = append(steps, st.Get("type").String())
	}
	if strings.Join(steps, " ") != "user_input thought function_call function_result" {
		t.Errorf("steps %v: %s", steps, u.bodies[1])
	}
	in := gjson.GetBytes(u.bodies[1], "input")
	if in.Get("2.id").String() != "call_1850980" || in.Get("2.arguments.city").String() != "Paris" || in.Get("2.signature").String() == "" ||
		in.Get("3.call_id").String() != "call_1850980" || in.Get("3.result.temperature").Int() != 22 ||
		gjson.GetBytes(u.bodies[1], "generation_config.tool_choice").String() != "none" {
		t.Errorf("Copilot was sent %s", u.bodies[1])
	}
	if h := u.headers[1].Get("X-Initiator"); h != "agent" {
		t.Errorf("a turn of tool results says initiator %q", h)
	}
}

// Every fixture OpenCode sent comes back from its Gemini form as it was
// sent, store aside (Copilot's CLI sends none).
func TestCopilotInteractionsBodyRoundTrips(t *testing.T) {
	for _, name := range []string{"text.req.json", "tool1.req.json", "tool2.req.json"} {
		var req ixRequest
		if err := json.Unmarshal([]byte(ixFixture(t, name)), &req); err != nil {
			t.Fatal(err)
		}
		g, err := ixGeminiBody(req)
		if err != nil {
			t.Fatal(err)
		}
		ix, err := geminiIxBody(g, "gemini-3.8-flash")
		if err != nil {
			t.Fatalf("%s: %v (%s)", name, err, g)
		}
		var got, want any
		json.Unmarshal(ix, &got)
		var w map[string]any
		json.Unmarshal([]byte(ixFixture(t, name)), &w)
		delete(w, "store")
		b, _ := json.Marshal(w)
		json.Unmarshal(b, &want)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s:\n%s\nwant\n%s", name, ix, b)
		}
	}
}

// A model Copilot lists on chat completions alone is asked there, as
// before, as is a Gemini request on Google's own route for the model that
// lists /interactions: only an Interactions request goes there.
func TestCopilotInteractionsOnlyItsModelsAndRoute(t *testing.T) {
	u := &copilotIxUp{ix: ixFixture(t, "text.sse")}
	s := copilotIx(t, u)
	if w := ixPost(t, s.Handler(), "", ixAs(t, "text.req.json", "copilot/gemini-3.5-pro")); w.Code != 200 || !strings.Contains(w.Body.String(), "from chat") {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	r := httptest.NewRequest("POST", "/v1beta/models/copilot/gemini-3.8-flash:generateContent",
		strings.NewReader(`{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}`))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "from chat") {
		t.Fatalf("generateContent: %d %s", w.Code, w.Body.String())
	}
	if got := u.asked(); !reflect.DeepEqual(got, []string{"/chat/completions", "/chat/completions"}) {
		t.Fatalf("Copilot was asked %v, want chat completions both times", got)
	}
}

// What an Interactions body can't say (Google's own search tool, which
// magpie serves on the chat path) goes on chat completions.
func TestCopilotInteractionsUnsaidGoesOnChat(t *testing.T) {
	u := &copilotIxUp{ix: ixFixture(t, "text.sse")}
	s := copilotIx(t, u)
	g := `{"model":"gemini-3.8-flash","stream":true,"contents":[{"role":"user","parts":[{"text":"hi"}]}],"tools":[{"googleSearch":{}}]}`
	if _, err := geminiIxBody([]byte(g), "gemini-3.8-flash"); err == nil {
		t.Fatal("a googleSearch tool was said in an Interactions body")
	}
	g = `{"model":"gemini-3.8-flash","contents":[{"role":"user","parts":[{"text":"hi"}]}],"generationConfig":{"thinkingConfig":{"thinkingBudget":512}}}`
	if _, err := geminiIxBody([]byte(g), "gemini-3.8-flash"); err == nil {
		t.Fatal("a thinking budget was said in an Interactions body")
	}
	_ = s
}

// A Copilot that doesn't serve /interactions for the account has the
// request on chat completions, and the next one goes there at once.
func TestCopilotInteractionsRefusedGoesOnChat(t *testing.T) {
	u := &copilotIxUp{refuse: http.StatusNotFound}
	s := copilotIx(t, u)
	for i := 0; i < 2; i++ {
		if w := ixPost(t, s.Handler(), "", ixAs(t, "text.req.json", "copilot/gemini-3.8-flash")); w.Code != 200 || !strings.Contains(w.Body.String(), "from chat") {
			t.Fatalf("turn %d: %d %s", i, w.Code, w.Body.String())
		}
	}
	if got := u.asked(); !reflect.DeepEqual(got, []string{"/interactions", "/chat/completions", "/chat/completions"}) {
		t.Fatalf("Copilot was asked %v", got)
	}
}

// A limit on /interactions is the account's, told as chat's would be,
// not asked again on chat.
func TestCopilotInteractionsLimitIsTold(t *testing.T) {
	u := &copilotIxUp{refuse: http.StatusTooManyRequests}
	s := copilotIx(t, u)
	w := ixPost(t, s.Handler(), "", ixAs(t, "text.req.json", "copilot/gemini-3.8-flash"))
	if w.Code != http.StatusTooManyRequests {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	for _, p := range u.asked() {
		if p != "/interactions" {
			t.Fatalf("Copilot was asked %v", u.asked())
		}
	}
}

// A stream that ends before interaction.completed is cut, and said so
// after what came.
func TestCopilotInteractionsCutStream(t *testing.T) {
	full := ixFixture(t, "text.sse")
	cut := full[:strings.Index(full, "event: interaction.completed")]
	u := &copilotIxUp{ix: cut}
	s := copilotIx(t, u)
	w := ixPost(t, s.Handler(), "", ixAs(t, "text.req.json", "copilot/gemini-3.8-flash"))
	body := w.Body.String()
	if !strings.Contains(body, "hello") || strings.Contains(body, `"status":"completed"`) {
		t.Fatalf("a cut stream read as whole: %s", body)
	}
}

// Another vendor's Chat API is asked chat completions, whatever it
// serves: the Interactions path is Copilot's.
func TestCopilotInteractionsNotOtherVendors(t *testing.T) {
	noRests()
	t.Cleanup(noRests)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	u := &copilotIxUp{ix: ixFixture(t, "text.sse")}
	srv := httptest.NewServer(u)
	t.Cleanup(srv.Close)
	if err := provider.Save(provider.Provider{ID: "other", Name: "Other", Key: "k-other", KeyProtocol: provider.Chat,
		Chat: srv.URL, Models: []string{"gemini-3.8-flash"}}); err != nil {
		t.Fatal(err)
	}
	w := ixPost(t, New().Handler(), "", ixAs(t, "text.req.json", "other/gemini-3.8-flash"))
	if w.Code != 200 || !strings.Contains(w.Body.String(), "from chat") {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if got := u.asked(); !reflect.DeepEqual(got, []string{"/chat/completions"}) {
		t.Fatalf("asked %v", got)
	}
}

// asCopilotShape is a stream's shape with the model as Copilot names it:
// the route answers with the model the client asked, copilot/<name>.
func asCopilotShape(shape []string) []string {
	for i := range shape {
		shape[i] = strings.ReplaceAll(shape[i], "model=copilot/", "model=")
	}
	return shape
}

// A model the user set to be asked on chat completions stays there.
func TestCopilotInteractionsKeepsTheUsersAPI(t *testing.T) {
	u := &copilotIxUp{ix: ixFixture(t, "text.sse")}
	s := copilotIx(t, u)
	// as SetModelAPI writes it, which asks the account's list served
	set := settings.Load()
	set.ModelAPIs = map[string]string{"copilot/gemini-3.8-flash": "chat"}
	if err := settings.Save(set); err != nil {
		t.Fatal(err)
	}
	if w := ixPost(t, s.Handler(), "", ixAs(t, "text.req.json", "copilot/gemini-3.8-flash")); w.Code != 200 || !strings.Contains(w.Body.String(), "from chat") {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if got := u.asked(); !reflect.DeepEqual(got, []string{"/chat/completions"}) {
		t.Fatalf("Copilot was asked %v", got)
	}
}
