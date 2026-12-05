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
	"time"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// advisedUpstream is a Chat Completions upstream serving executor models,
// which call advisor() once offered, and advisor models (adv-pro and the
// group test's adv-long), which answer with advice, or fail with fail when
// that is set.
type advisedUpstream struct {
	mu        sync.Mutex
	exec      []string // the executor's requests
	advisor   []string // the advisor model's
	fail      int      // the advisor model's status, 0 = answers
	empty     bool     // the advisor model answers 200 with no text
	truncated bool     // the advisor model spends its budget on thinking
}

func (u *advisedUpstream) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/models" {
		io.WriteString(w, `{"data":[{"id":"gemini-4-hydrogen","name":"gemini-4-hydrogen","model_picker_enabled":true,"policy":{"state":"enabled"},"supported_endpoints":["/chat/completions"],"capabilities":{"type":"chat"}}]}`)
		return
	}
	b, _ := io.ReadAll(r.Body)
	q := gjson.ParseBytes(b)
	u.mu.Lock()
	defer u.mu.Unlock()
	w.Header().Set("Content-Type", "text/event-stream")
	if model := q.Get("model").String(); model == "adv-pro" || model == "adv-long" || model == "gemini-4-hydrogen" {
		u.advisor = append(u.advisor, string(b))
		if u.fail != 0 {
			w.WriteHeader(u.fail)
			io.WriteString(w, `{"error":{"message":"slow down","type":"rate_limit_error"}}`)
			return
		}
		if u.empty {
			io.WriteString(w, chatSSE("", "", ""))
			return
		}
		if u.truncated {
			io.WriteString(w, `data: {"id":"c","object":"chat.completion.chunk","model":"m","choices":[{"index":0,"delta":{"reasoning_content":"thinking"},"finish_reason":null}]}`+"\n\n")
			io.WriteString(w, `data: {"id":"c","object":"chat.completion.chunk","model":"m","choices":[{"index":0,"delta":{},"finish_reason":"length"}]}`+"\n\n")
			io.WriteString(w, "data: [DONE]\n\n")
			return
		}
		io.WriteString(w, chatSSE("Check the tests first.", "", ""))
		return
	}
	u.exec = append(u.exec, string(b))
	msgs := q.Get("messages").Array()
	offered := false
	for _, t := range q.Get("tools").Array() {
		offered = offered || t.Get("function.name").String() == advisorTool
	}
	switch {
	case len(msgs) > 0 && msgs[len(msgs)-1].Get("role").String() == "tool":
		io.WriteString(w, chatSSE("Done.", "", ""))
	case offered:
		io.WriteString(w, chatSSE("Let me ask.", advisorTool, "{}"))
	default:
		io.WriteString(w, chatSSE("ok", "", ""))
	}
}

// advisedSetup saves an executor provider (v, glm-5.1) and an advisor's
// (adv, adv-pro) at one advisedUpstream.
func advisedSetup(t *testing.T) *advisedUpstream {
	u, _ := advisedSetupWithURL(t)
	return u
}

func advisedSetupWithURL(t *testing.T) (*advisedUpstream, string) {
	t.Helper()
	fresh(t)
	u := &advisedUpstream{}
	srv := httptest.NewServer(u)
	t.Cleanup(srv.Close)
	for _, p := range []provider.Provider{
		{ID: "v", Name: "V", Key: "k", Chat: srv.URL + "/v1", Models: []string{"glm-5.1"}},
		{ID: "adv", Name: "Adv", Key: "k", Chat: srv.URL + "/v1", Models: []string{"adv-pro"}},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	return u, srv.URL
}

// sendAdvised is Claude Code's advised turn, body, streamed or not, and
// the reply's content blocks.
func sendAdvised(t *testing.T, s *Server, body string, stream bool) []map[string]any {
	t.Helper()
	if !stream {
		body = strings.Replace(body, `"stream":true`, `"stream":false`, 1)
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/v1/messages?beta=true", strings.NewReader(body))
	req.Header.Set("User-Agent", "claude-cli/2.1.316 (external, cli)")
	req.Header.Set("Authorization", "Bearer "+Token)
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if !stream {
		var out struct {
			Content []map[string]any `json:"content"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("%v: %s", err, rec.Body)
		}
		return out.Content
	}
	// the blocks as a client puts them together from the stream
	var blocks []map[string]any
	for _, line := range strings.Split(rec.Body.String(), "\n") {
		data, ok := strings.CutPrefix(line, "data: ")
		if !ok {
			continue
		}
		ev := gjson.Parse(data)
		switch ev.Get("type").String() {
		case "content_block_start":
			var b map[string]any
			json.Unmarshal([]byte(ev.Get("content_block").Raw), &b)
			blocks = append(blocks, b)
		case "content_block_delta":
			if d := ev.Get("delta"); d.Get("type").String() == "text_delta" && len(blocks) > 0 {
				blocks[len(blocks)-1]["text"] = blocks[len(blocks)-1]["text"].(string) + d.Get("text").String()
			}
		}
	}
	return blocks
}

func blockTypes(blocks []map[string]any) string {
	var out []string
	for _, b := range blocks {
		out = append(out, b["type"].(string))
	}
	return strings.Join(out, ",")
}

// Claude Code's advisor on a model whose upstream has none (Awad_Yoo on
// X): magpie offers the model an advisor tool, asks the advisor model when
// it is called, and tells Claude Code of it as Anthropic's server does, a
// server_tool_use and an advisor_tool_result with the advice, before the
// model's answer. Before, the advisor was left out and Claude Code's
// instructions for it said to be void.
func TestAdvisorServedForAVendorModel(t *testing.T) {
	for _, stream := range []bool{true, false} {
		u := advisedSetup(t)
		s := New()
		blocks := sendAdvised(t, s, advisorTurn("v/glm-5.1", "adv/adv-pro"), stream)
		if got := blockTypes(blocks); got != "text,server_tool_use,advisor_tool_result,text" {
			t.Fatalf("stream=%t: blocks %s: %v", stream, got, blocks)
		}
		call, result := blocks[1], blocks[2]
		id, _ := call["id"].(string)
		if call["name"] != advisorTool || !strings.HasPrefix(id, "srvtoolu_") || result["tool_use_id"] != id {
			t.Fatalf("stream=%t: call %v, result %v", stream, call, result)
		}
		content, _ := result["content"].(map[string]any)
		if content["type"] != "advisor_result" || content["text"] != "Check the tests first." {
			t.Fatalf("stream=%t: advice %v", stream, content)
		}
		// what it says after goes on from what it said before, as after a
		// search
		if after, _ := blocks[3]["text"].(string); strings.TrimSpace(after) != "Done." {
			t.Fatalf("stream=%t: answer %v", stream, blocks[3])
		}
		u.mu.Lock()
		exec, adv := u.exec, u.advisor
		u.mu.Unlock()
		if len(exec) != 2 || len(adv) != 1 {
			t.Fatalf("stream=%t: %d executor requests, %d advisor's", stream, len(exec), len(adv))
		}
		// the executor is offered the tool, Claude Code's instructions for
		// it as written, none said to be void
		if !strings.Contains(exec[0], `"name":"advisor"`) || !strings.Contains(exec[0], "You have access to an `advisor` tool") || strings.Contains(exec[0], advisorGone) {
			t.Fatalf("stream=%t: executor sent %s", stream, exec[0])
		}
		if strings.Contains(exec[0], "advisor_2026") {
			t.Fatalf("stream=%t: the server tool went upstream: %s", stream, exec[0])
		}
		// the advisor is asked the conversation, with no tool to call
		a := gjson.Parse(adv[0])
		if !strings.Contains(adv[0], `"hi"`) || !strings.Contains(adv[0], "Let me ask.") || a.Get("tool_choice").String() != "none" {
			t.Fatalf("stream=%t: advisor asked %s", stream, adv[0])
		}
		// and not the executor's instructions to call it, nor that it is
		// gone: it answered as the executor that it has no advisor (#6804)
		if strings.Contains(adv[0], "You have access to an `advisor` tool") || strings.Contains(adv[0], advisorGone) {
			t.Fatalf("stream=%t: the advisor was told of itself: %s", stream, adv[0])
		}
		for _, tl := range a.Get("tools").Array() {
			if tl.Get("function.name").String() == advisorTool {
				t.Fatalf("stream=%t: the advisor was offered itself: %s", stream, adv[0])
			}
		}
		// the advice reaches the executor as the call's result
		if !strings.Contains(exec[1], "Check the tests first.") {
			t.Fatalf("stream=%t: the advice never reached the model: %s", stream, exec[1])
		}
	}
}

// A Copilot Gemini advisor gets the same thinking room as an ordinary
// Copilot request. Its model has no published output limit in the fixture,
// so adviceFor starts at the 4096 fallback before the translated Chat
// request leaves room for Gemini's default thinking.
func TestAdvisorCopilotGeminiGetsThinkingRoom(t *testing.T) {
	u, apiURL := advisedSetupWithURL(t)
	os.MkdirAll(filepath.Dir(provider.Path()), 0o755)
	if err := os.WriteFile(filepath.Join(filepath.Dir(provider.Path()), "logins.json"), mustJSON([]map[string]any{
		{"agent": "copilot", "user": "hubot", "plan": "Pro", "on": true, "seen": time.Now(), "auth": map[string]string{"oauth_token": "gho_hubot_advisor"}},
	}), 0o600); err != nil {
		t.Fatal(err)
	}
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/token") {
			json.NewEncoder(w).Encode(map[string]any{"token": "sess-advisor", "expires_at": time.Now().Add(time.Hour).Unix(), "endpoints": map[string]string{"api": apiURL}})
			return
		}
		io.WriteString(w, `{"copilot_plan":"individual"}`)
	}))
	t.Cleanup(gh.Close)
	oldTok, oldUser := provider.CopilotTokenURL, provider.CopilotUserURL
	provider.CopilotTokenURL, provider.CopilotUserURL = gh.URL+"/token", gh.URL+"/user"
	t.Cleanup(func() { provider.CopilotTokenURL, provider.CopilotUserURL = oldTok, oldUser })

	sendAdvised(t, New(), advisorTurn("v/glm-5.1", "copilot/gemini-4-hydrogen"), false)
	u.mu.Lock()
	defer u.mu.Unlock()
	if len(u.advisor) != 1 {
		t.Fatalf("%d advisor requests, want 1", len(u.advisor))
	}
	if got := gjson.Get(u.advisor[0], "max_tokens").Int(); got != adviceMaxTokens+24000 {
		t.Fatalf("advisor max_tokens %d, want %d: %s", got, adviceMaxTokens+24000, u.advisor[0])
	}
}

// #8333: the advisor uses its model's configured Max output instead of a
// fixed 4096 budget, and a max_tokens reply with no text is a normal,
// well-formed advisor result rather than the catch-all unavailable error.
func TestAdvisorUsesModelOutputLimitAndReturnsTruncation(t *testing.T) {
	u := advisedSetup(t)
	if err := provider.SetModelOutput("adv/adv-pro", 8192); err != nil {
		t.Fatal(err)
	}
	if got := advisorMaxTokens("adv/adv-pro"); got != 8192 {
		t.Fatalf("advisor limit %d, want 8192", got)
	}
	u.truncated = true
	blocks := sendAdvised(t, New(), advisorTurn("v/glm-5.1", "adv/adv-pro"), false)
	if got := blockTypes(blocks); got != "text,server_tool_use,advisor_tool_result,text" {
		t.Fatalf("blocks %s: %v", got, blocks)
	}
	u.mu.Lock()
	advisor := gjson.Parse(u.advisor[0])
	u.mu.Unlock()
	if got := advisor.Get("max_tokens").Int(); got != 8192 {
		t.Fatalf("advisor max_tokens %d, want 8192: %s", got, advisor.Raw)
	}
	content, _ := blocks[2]["content"].(map[string]any)
	if content["type"] != "advisor_result" || !strings.Contains(content["text"].(string), "truncated") {
		t.Fatalf("truncated result %v", blocks[2])
	}
}

// A group advisor reads the output limits of its actual members, not the
// first member's id through Resolve. A max_tokens reply that spends the
// budget on thinking is still returned to the executor as a normal,
// explicitly truncated advisor result (#8333).
func TestAdvisorGroupUsesMemberOutputLimitAndReturnsTruncation(t *testing.T) {
	u, apiURL := advisedSetupWithURL(t)
	if err := provider.SetModelOutput("adv/adv-pro", 8192); err != nil {
		t.Fatal(err)
	}
	if err := provider.Save(provider.Provider{
		ID: "adv2", Name: "Adv 2", Key: "k", Chat: apiURL + "/v1", Models: []string{"adv-long"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetModelOutput("adv2/adv-long", 16384); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{
		ID:      "advisor",
		Name:    "Advisor",
		Members: []string{"adv/adv-pro", "adv2/adv-long"},
		Routing: provider.Ordered,
	}); err != nil {
		t.Fatal(err)
	}
	if got := advisorMaxTokens("group/advisor"); got != 16384 {
		t.Fatalf("group advisor limit %d, want 16384", got)
	}
	u.truncated = true
	blocks := sendAdvised(t, New(), advisorTurn("v/glm-5.1", "group/advisor"), false)
	if got := blockTypes(blocks); got != "text,server_tool_use,advisor_tool_result,text" {
		t.Fatalf("blocks %s: %v", got, blocks)
	}
	u.mu.Lock()
	asked := append([]string(nil), u.advisor...)
	u.mu.Unlock()
	if len(asked) != 2 {
		t.Fatalf("%d group members asked, want both: %v", len(asked), asked)
	}
	first, second := gjson.Parse(asked[0]), gjson.Parse(asked[1])
	if got := first.Get("max_tokens").Int(); got != 8192 || first.Get("model").String() != "adv-pro" {
		t.Fatalf("first group member max_tokens %d model %q, want its own 8192: %s", got, first.Get("model").String(), first.Raw)
	}
	if got := second.Get("max_tokens").Int(); got != 16384 || second.Get("model").String() != "adv-long" {
		t.Fatalf("second group member max_tokens %d model %q, want its own 16384: %s", got, second.Get("model").String(), second.Raw)
	}
	content, _ := blocks[2]["content"].(map[string]any)
	if content["type"] != "advisor_result" || !strings.Contains(content["text"].(string), "truncated") {
		t.Fatalf("truncated group result %v", blocks[2])
	}
}

// The next turn has the advisor's blocks in the assistant's message, as
// Claude Code echoes them back: they go to the model as its call and the
// call's result, the assistant's message split around them.
func TestAdvisorHistoryGoesBackAsACall(t *testing.T) {
	u := advisedSetup(t)
	body := advisorTurn("v/glm-5.1", "adv/adv-pro")
	turn := `{"role":"assistant","content":[{"type":"text","text":"Let me ask."},` +
		`{"type":"server_tool_use","id":"srvtoolu_abc","name":"advisor","input":{}},` +
		`{"type":"advisor_tool_result","tool_use_id":"srvtoolu_abc","content":{"type":"advisor_result","text":"Check the tests first."}},` +
		`{"type":"text","text":"Done."}]},{"role":"user","content":[{"type":"text","text":"thanks"}]}`
	body = strings.Replace(body, `"output_config":{"effort":"medium"}}]`, `"output_config":{"effort":"medium"}},`+turn+`]`, 1)
	if !strings.Contains(body, "srvtoolu_abc") {
		t.Fatal("fixture not changed")
	}
	sendAdvised(t, New(), body, true)
	u.mu.Lock()
	sent := u.exec[0]
	u.mu.Unlock()
	var shape []string
	for _, m := range gjson.Get(sent, "messages").Array() {
		s := m.Get("role").String()
		if m.Get("tool_calls.0.function.name").String() == advisorTool {
			s += "+advisor()"
		}
		if m.Get("role").String() == "tool" && !strings.Contains(m.Get("content").Raw, "Check the tests first.") {
			t.Fatalf("result lost: %s", sent)
		}
		shape = append(shape, s)
	}
	got := strings.Join(shape, ",")
	if !strings.Contains(got, "assistant+advisor(),tool,assistant,user") {
		t.Fatalf("messages %s: %s", got, sent)
	}
	call := gjson.Get(sent, `messages.#(role=="assistant").tool_calls.0.id`).String()
	res := gjson.Get(sent, `messages.#(role=="tool").tool_call_id`).String()
	if call == "" || call != res {
		t.Fatalf("call %q, result %q: %s", call, res, sent)
	}
}

// An advisor that fails is told as Anthropic's server tells it, an
// advisor_tool_result_error with its code, and the model goes on.
func TestAdvisorFailureIsAnErrorCode(t *testing.T) {
	u := advisedSetup(t)
	u.fail = 429
	blocks := sendAdvised(t, New(), advisorTurn("v/glm-5.1", "adv/adv-pro"), false)
	if got := blockTypes(blocks); got != "text,server_tool_use,advisor_tool_result,text" {
		t.Fatalf("blocks %s: %v", got, blocks)
	}
	content, _ := blocks[2]["content"].(map[string]any)
	if content["type"] != "advisor_tool_result_error" || content["error_code"] == "" {
		t.Fatalf("result %v", blocks[2])
	}
}

// A failed advisor call is in app.log with what the gateway knows of it
// (#7354: the call ran and was billed, the client got only error_code
// "unavailable", and app.log held nothing of it, so a timeout, a broken
// reply and a refused request looked the same): the advisor's model, how
// long the ask took, the upstream's status and message, and the code the
// client is told. A 200 with no advice in it is logged too — the call the
// provider answers and bills while its result never reaches the model.
func TestAdvisorFailureIsLogged(t *testing.T) {
	u := advisedSetup(t)
	u.fail = 503
	l := catchLog(t)
	blocks := sendAdvised(t, New(), advisorTurn("v/glm-5.1", "adv/adv-pro"), false)
	content, _ := blocks[2]["content"].(map[string]any)
	if content["error_code"] != "overloaded" {
		t.Fatalf("error_code %v", content)
	}
	line := l.String()
	for _, want := range []string{"advisor", "adv/adv-pro", "503", "slow down", `"overloaded"`} {
		if !strings.Contains(line, want) {
			t.Fatalf("the log holds no %q: %s", want, line)
		}
	}

	// the call the upstream answers and bills, with nothing in it for the
	// model: the client is told "unavailable", and the log says the answer
	// came back empty rather than failed
	u.mu.Lock()
	u.fail, u.empty = 0, true
	u.mu.Unlock()
	blocks = sendAdvised(t, New(), advisorTurn("v/glm-5.1", "adv/adv-pro"), false)
	content, _ = blocks[2]["content"].(map[string]any)
	if content["error_code"] != "unavailable" {
		t.Fatalf("error_code %v", content)
	}
	line = l.String()
	if !strings.Contains(line, "no advice") || !strings.Contains(line, `"unavailable"`) ||
		!strings.Contains(line, `stop_reason "end_turn"`) || !strings.Contains(line, "output tokens of 4096") {
		t.Fatalf("the empty answer isn't logged: %s", line)
	}
}

// Who runs the advisor: Anthropic's server for a Claude model with a Claude
// advisor of the same provider, magpie for a model magpie can ask the
// advisor beside, nobody for an advisor model magpie doesn't serve or a
// tool of the client's own by the name.
func TestAdvisedHere(t *testing.T) {
	fresh(t)
	for _, p := range []provider.Provider{
		{ID: "relay", Name: "Relay", Key: "k", Anthropic: "http://127.0.0.1:1", Models: []string{"claude-opus-5-5", "claude-sonnet-5-5"}},
		{ID: "v", Name: "V", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"glm-5.1"}},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	rp, err := provider.Find("relay")
	if err != nil {
		t.Fatal(err)
	}
	vp, err := provider.Find("v")
	if err != nil {
		t.Fatal(err)
	}
	relay, v := *rp, *vp
	for _, c := range []struct {
		name  string
		p     provider.Provider
		to    provider.Protocol
		model string
		body  string
		want  bool
	}{
		{"native", relay, provider.Anthropic, "claude-sonnet-5-5", advisorTurn("relay/claude-sonnet-5-5", "relay/claude-opus-5-5"), false},
		{"vendor model", v, provider.Chat, "glm-5.1", advisorTurn("v/glm-5.1", "relay/claude-opus-5-5"), true},
		{"another provider's advisor", relay, provider.Anthropic, "claude-sonnet-5-5", advisorTurn("relay/claude-sonnet-5-5", "v/glm-5.1"), true},
		{"unknown advisor", v, provider.Chat, "glm-5.1", advisorTurn("v/glm-5.1", "nobody/x"), false},
		{"no advisor", v, provider.Chat, "glm-5.1", claudeCodeTurn("v/glm-5.1", "x"), false},
		{"client's own advisor", v, provider.Chat, "glm-5.1", strings.Replace(advisorTurn("v/glm-5.1", "relay/claude-opus-5-5"), `{"name":"Read"`, `{"name":"advisor","input_schema":{"type":"object"}},{"name":"Read"`, 1), false},
	} {
		if got := advisedHere(nil, c.p, provider.Anthropic, c.to, c.model, []byte(c.body), nil); got != c.want {
			t.Errorf("%s: advisedHere %t, want %t", c.name, got, c.want)
		}
	}
}

// Claude Desktop and other agents send the advisor model under their listed
// aliases or spellings (mythos-magpie-<n>, magpie-<n>.anthropic.<model>,
// anthropic/magpie-<n>, desktopTierAlias, flat ~, dashed Claude versions,
// :effort, [1m], un-restarted DesktopTiers picks, and auto/ refs with auto
// groups off): advisedHere, readAdvised and translate resolve it via
// advisorNamed so magpie runs the advisor instead of stripping it.
func TestAdvisorDesktopAliasServed(t *testing.T) {
	u := advisedSetup(t)
	if err := provider.SetModelEfforts("adv/adv-pro", []string{"low", "high"}); err != nil {
		t.Fatal(err)
	}
	if err := provider.Save(provider.Provider{ID: "adv2", Name: "Adv2", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"adv-pro"}}); err != nil {
		t.Fatal(err)
	}
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Key: "k", Anthropic: "http://127.0.0.1:1", Models: []string{"claude-opus-5-5", "claude-sonnet-5-5"}}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetModelEfforts("relay/claude-opus-5-5", []string{"low", "high"}); err != nil {
		t.Fatal(err)
	}
	var execAlias, advAlias, relayOpusAlias string
	shown, _ := provider.CatalogFor("claude-desktop")
	for _, e := range shown {
		switch e.ID {
		case "v/glm-5.1":
			execAlias = DesktopID(e)
		case "adv/adv-pro":
			advAlias = DesktopID(e)
		case "relay/claude-opus-5-5":
			relayOpusAlias = DesktopID(e)
		}
	}
	if !strings.HasPrefix(execAlias, "anthropic/magpie-") || !strings.HasPrefix(advAlias, "mythos-magpie-") || !strings.HasPrefix(relayOpusAlias, "magpie-") {
		t.Fatalf("unexpected desktop aliases: exec=%q adv=%q relayOpus=%q", execAlias, advAlias, relayOpusAlias)
	}

	rp, err := provider.Find("relay")
	if err != nil {
		t.Fatal(err)
	}
	vp, err := provider.Find("v")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name  string
		p     provider.Provider
		to    provider.Protocol
		model string
		adv   string
		want  bool
	}{
		{"native desktop alias", *rp, provider.Anthropic, "claude-sonnet-5-5", relayOpusAlias, false},
		{"vendor with mythos-magpie", *vp, provider.Chat, "glm-5.1", advAlias, true},
		{"vendor with mythos-magpie 1M", *vp, provider.Chat, "glm-5.1", advAlias + "[1m]", true},
		{"vendor with mythos-magpie effort", *vp, provider.Chat, "glm-5.1", advAlias + ":high[1m]", true},
		{"vendor with flat 1M", *vp, provider.Chat, "glm-5.1", "adv~adv-pro[1m]", true},
		{"vendor with anthropic/magpie", *vp, provider.Chat, "glm-5.1", execAlias, true},
		{"relay with other mythos-magpie", *rp, provider.Anthropic, "claude-sonnet-5-5", advAlias, true},
	} {
		if got := advisedHere(nil, c.p, provider.Anthropic, c.to, c.model, []byte(advisorTurn("v/glm-5.1", c.adv)), nil); got != c.want {
			t.Errorf("%s: advisedHere %t, want %t", c.name, got, c.want)
		}
	}

	// An auto/<model> advisor ref keeps working after the user turns off
	// auto groups (AutoStandInFor).
	if err := provider.SetAutoGroups(false); err != nil {
		t.Fatal(err)
	}
	if !advisedHere(nil, *vp, provider.Anthropic, provider.Chat, "glm-5.1", []byte(advisorTurn("v/glm-5.1", "auto/adv-pro")), nil) {
		t.Fatal("auto/adv-pro dropped when auto groups are off")
	}
	if err := provider.SetAutoGroups(true); err != nil {
		t.Fatal(err)
	}

	s := New()
	// Alias with :high[1m] suffix resolves to the served advisor model.
	blocks := sendAdvised(t, s, advisorTurn(execAlias, advAlias+":high[1m]"), false)
	if got := blockTypes(blocks); got != "text,server_tool_use,advisor_tool_result,text" {
		t.Fatalf("blocks %s: %v", got, blocks)
	}
	content, _ := blocks[2]["content"].(map[string]any)
	if content["type"] != "advisor_result" || content["text"] != "Check the tests first." {
		t.Fatalf("advice %v", content)
	}
	u.mu.Lock()
	if len(u.advisor) != 1 || gjson.Get(u.advisor[0], "model").String() != "adv-pro" {
		t.Fatalf("advisor requests %v", u.advisor)
	}
	u.advisor = nil
	u.mu.Unlock()

	// Un-restarted Claude Desktop session asking for Claude's own tier id
	// resolves through DesktopTiers.
	if err := SetDesktopTier("opus", "adv/adv-pro"); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/v1/messages?beta=true", strings.NewReader(strings.Replace(advisorTurn(execAlias, "claude-fable-5-2"), `"claude-fable-5-2"`, `"claude-opus-4-7"`, 1)))
	req.Header.Set("User-Agent", "claude-cli/2.1.321 (external, claude-desktop)")
	req.Header.Set("Authorization", "Bearer "+Token)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	u.mu.Lock()
	advCount := len(u.advisor)
	u.mu.Unlock()
	if advCount != 1 {
		t.Fatalf("desktop tier advisor called %d times, want 1: %s", advCount, rec.Body.String())
	}
}

// An advisor call magpie runs is recorded in the session of the Claude
// Code request it is made for, as "advisor", not as a turn
// (JohnRee97129809 on X: the advisor's calls were all under "No session
// ID"). Claude Code names its session in X-Claude-Code-Session-Id on
// the request that offers the advisor; the call magpie makes for it
// carried none, so its route and row had no session.
func TestAdvisorCallInItsRequestsSession(t *testing.T) {
	advisedSetup(t)
	s := New()
	const session = "5b0c2f9e-7f1a-4c3e-9d2b-8a6e4f1c0d37"
	body := strings.Replace(advisorTurn("v/glm-5.1", "adv/adv-pro"), `"stream":true`, `"stream":false`, 1)
	req := httptest.NewRequest("POST", "/v1/messages?beta=true", strings.NewReader(body))
	req.Header.Set("User-Agent", "claude-cli/2.1.327 (external, cli)")
	req.Header.Set("Authorization", "Bearer "+Token)
	req.Header.Set("X-Claude-Code-Session-Id", session)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	lead, adv := advisedRoutes(t, s)
	if lead.Session != session || lead.Kind != "" || !lead.turn {
		t.Fatalf("the request's own route: session %q, kind %q, turn %t", lead.Session, lead.Kind, lead.turn)
	}
	if adv.Session != session || adv.Kind != usage.KindAdvisor || adv.turn {
		t.Fatalf("the advisor's route: session %q, kind %q, turn %t", adv.Session, adv.Kind, adv.turn)
	}
	var row usage.Record
	deadline := time.Now().Add(10 * time.Second)
	for row.RouteID == 0 && time.Now().Before(deadline) {
		for _, u := range usage.Load(time.Time{}) {
			if u.RouteID == adv.ID {
				row = u
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	if row.Session != session || row.NativeSession != session || row.Kind != usage.KindAdvisor {
		t.Fatalf("the advisor's row: session %q, native %q, kind %q", row.Session, row.NativeSession, row.Kind)
	}
}

// advisedRoutes is the route of s's request for the executor, v/glm-5.1,
// and of its advisor call, adv/adv-pro.
func advisedRoutes(t *testing.T, s *Server) (lead, adv Route) {
	t.Helper()
	s.trace.mu.Lock()
	defer s.trace.mu.Unlock()
	for _, r := range s.trace.routes {
		switch r.Model {
		case "v/glm-5.1":
			lead = *r
		case "adv/adv-pro":
			adv = *r
		}
	}
	if lead.ID == 0 || adv.ID == 0 {
		t.Fatalf("routes: the request's %d, the advisor's %d", lead.ID, adv.ID)
	}
	return lead, adv
}
