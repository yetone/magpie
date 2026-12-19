package gateway

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// TestReasoningReplayed (#388): Codex offers its web_search, so its request
// to a provider that doesn't search by itself is translated, and the turn's
// reasoning was left out of it. A thinking model served on the Responses
// API (DeepSeek: "The reasoning_text in the thinking mode must be passed
// back") or on chat completions under its own name gets it back; OpenAI's
// own reads only its sealed reasoning and is sent none.
func TestReasoningReplayed(t *testing.T) {
	fresh(t)
	var mu sync.Mutex
	var got []string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		got = append(got, string(b))
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		if strings.HasSuffix(r.URL.Path, "/chat/completions") {
			io.WriteString(w, sse(`data: {"id":"c","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"role":"assistant","content":"ok"}}]}`,
				`data: {"id":"c","object":"chat.completion.chunk","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`, `data: [DONE]`))
			return
		}
		io.WriteString(w, sse(`data: {"type":"response.created","response":{"id":"r","status":"in_progress","output":[]}}`,
			`data: {"type":"response.completed","response":{"id":"r","status":"completed","output":[],"usage":{"input_tokens":1,"output_tokens":1}}}`))
	}))
	defer up.Close()
	if err := provider.Save(provider.Provider{ID: "resp", Name: "Resp", Key: "k", Models: []string{"deepseek-flash"}, Responses: up.URL + "/v1"}); err != nil {
		t.Fatal(err)
	}
	if err := provider.Save(provider.Provider{ID: "chat", Name: "Chat", Key: "k", Models: []string{"deepseek-flash"}, Chat: up.URL + "/v1"}); err != nil {
		t.Fatal(err)
	}
	ask := func(model, reasoning string) string {
		mu.Lock()
		got = nil
		mu.Unlock()
		body := `{"model":"` + model + `","stream":true,"tools":[{"type":"function","name":"sh","parameters":{"type":"object"}},{"type":"web_search"}],"input":[
			{"type":"message","role":"user","content":[{"type":"input_text","text":"hi"}]},` + reasoning + `,
			{"type":"function_call","call_id":"c1","name":"sh","arguments":"{}"},
			{"type":"function_call_output","call_id":"c1","output":"ok"}]}`
		if code, b := post(t, "/v1/responses", body); code != 200 {
			t.Fatalf("%s: %d %s", model, code, b)
		}
		mu.Lock()
		defer mu.Unlock()
		if len(got) != 1 {
			t.Fatalf("%s: upstream asked %d times", model, len(got))
		}
		return got[0]
	}

	var q struct {
		Input []struct {
			Type    string           `json:"type"`
			Content []map[string]any `json:"content"`
		} `json:"input"`
	}
	sent := ask("resp/deepseek-flash", `{"type":"reasoning","summary":[{"type":"summary_text","text":"short"}],"content":[{"type":"reasoning_text","text":"THINK"}]}`)
	if err := json.Unmarshal([]byte(sent), &q); err != nil {
		t.Fatal(err)
	}
	var kinds []string
	for _, it := range q.Input {
		kinds = append(kinds, it.Type)
	}
	if strings.Join(kinds, ",") != "message,reasoning,function_call,function_call_output" || q.Input[1].Content[0]["type"] != "reasoning_text" || q.Input[1].Content[0]["text"] != "THINK" {
		t.Fatalf("Responses upstream sent %s", sent)
	}
	// what magpie handed Codex of a translated reply: the summary alone
	if sent := ask("resp/deepseek-flash", `{"type":"reasoning","summary":[{"type":"summary_text","text":"SUMMED"}]}`); !strings.Contains(sent, `"text":"SUMMED","type":"reasoning_text"`) {
		t.Fatalf("summary not replayed: %s", sent)
	}
	if sent := ask("chat/deepseek-flash", `{"type":"reasoning","summary":[{"type":"summary_text","text":"CHATTHINK"}]}`); !strings.Contains(sent, `"reasoning_content":"CHATTHINK"`) {
		t.Fatalf("chat upstream sent %s", sent)
	}

	// OpenAI's own is sent no plain reasoning
	r, err := parseResponses([]byte(`{"model":"m","input":[{"type":"message","role":"user","content":"hi"},{"type":"reasoning","summary":[{"type":"summary_text","text":"x"}]},{"type":"function_call","call_id":"c","name":"sh","arguments":"{}"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, host := range []string{"api.openai.com", "chatgpt.com"} {
		if b := buildResponses(r, "gpt", host, false); strings.Contains(string(b), `"reasoning"`) {
			t.Fatalf("%s sent reasoning: %s", host, b)
		}
	}
	// nor another model behind someone else's Responses API, which may
	// pass it on to OpenAI's
	if b := buildResponses(r, "gpt-5.4", "relay.example", false); strings.Contains(string(b), `"reasoning"`) {
		t.Fatalf("gpt-5.4 sent reasoning: %s", b)
	}
	if b := buildResponses(r, "deepseek-v4.1-flash", "relay.example", false); !strings.Contains(string(b), `"reasoning_text"`) {
		t.Fatalf("deepseek sent no reasoning: %s", b)
	}
}

// #10761: a Responses upstream that writes its reasoning with its text in
// it (Shale, Qwen4) reads that text back between tool calls, and reads
// none of a summary. Magpie hands the client such an item as one it makes
// — the text a summary, nothing sealed (#2855) — and, the replay gate
// naming DeepSeek alone, sent it back summary-only: the upstream read
// nothing of the turn it had written itself, silently, for there is no
// 400. Outside the hosts that read only the reasoning they sealed
// themselves (replaysReasoning), the text magpie kept is given back to
// the upstream that wrote it: an item of the conversation's own, neither
// sealed nor carrying its text, has the summary it rides with put back as
// reasoning_text. An item with its text already, one with a seal, and one
// with no text to give go as they came.

// shaleish is such an upstream: it writes its reasoning with its text in
// it, a seal of its own and an empty summary, answers a turn that carries
// a function call with one, and a continuation with a plain OK. Every
// request's input is kept.
type shaleish struct {
	mu     sync.Mutex
	inputs [][]map[string]any
}

func (u *shaleish) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	if strings.HasSuffix(r.URL.Path, "/models") {
		io.WriteString(w, `{"models":[{"slug":"shale-0.6","visibility":"list"}]}`)
		return
	}
	var q struct {
		Input  []map[string]any `json:"input"`
		Stream bool             `json:"stream"`
	}
	json.Unmarshal(b, &q)
	u.mu.Lock()
	u.inputs = append(u.inputs, q.Input)
	n := len(u.inputs)
	u.mu.Unlock()
	reasoning := `{"type":"reasoning","id":"rs_shale1","summary":[],"content":[{"type":"reasoning_text","text":"counting the lines"}],"encrypted_content":"shaleseal0000000000000000000000000"}`
	call := `{"type":"function_call","call_id":"call_1","name":"probe_state","arguments":"{}"}`
	ok := `{"type":"message","id":"msg1","role":"assistant","status":"completed","content":[{"type":"output_text","text":"OK"}]}`
	if n == 1 {
		if q.Stream {
			w.Header().Set("Content-Type", "text/event-stream")
			io.WriteString(w, sse(
				`data: {"type":"response.created","response":{"id":"resp_sh1","status":"in_progress"}}`,
				`data: {"type":"response.output_item.done","output_index":0,"item":`+reasoning+`}`,
				`data: {"type":"response.output_item.done","output_index":1,"item":`+call+`}`,
				`data: {"type":"response.completed","response":{"id":"resp_sh1","status":"completed","output":[`+reasoning+`,`+call+`],"usage":{"input_tokens":191,"output_tokens":3}}}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"id":"resp_sh1","object":"response","status":"completed","output":[%s,%s],"usage":{"input_tokens":191,"output_tokens":3}}`, reasoning, call)
		return
	}
	if q.Stream {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, sse(
			`data: {"type":"response.created","response":{"id":"resp_sh2","status":"in_progress"}}`,
			`data: {"type":"response.output_item.done","output_index":0,"item":`+ok+`}`,
			`data: {"type":"response.completed","response":{"id":"resp_sh2","status":"completed","output":[`+ok+`],"usage":{"input_tokens":512,"output_tokens":2}}}`))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	fmt.Fprintf(w, `{"id":"resp_sh2","object":"response","status":"completed","output":[%s],"usage":{"input_tokens":512,"output_tokens":2}}`, ok)
}

func (u *shaleish) asked() [][]map[string]any {
	u.mu.Lock()
	defer u.mu.Unlock()
	return append([][]map[string]any(nil), u.inputs...)
}

// shaleTurn carries on the turn the reply of shaleish's first ask began:
// its reasoning item as the client stores it (assertResendable's shape),
// the call it made and what answered it, beside what the client held of
// its own — the item as the upstream wrote it, one that rides a seal with
// only a summary, and one with nothing to give.
func shaleTurn(item string) string {
	return `{"model":"sh/shale-0.6","stream":true,"store":false,"reasoning":{"effort":"high"},"input":[` +
		`{"type":"message","role":"user","content":[{"type":"input_text","text":"count the lines"}]},` +
		item + `,` +
		`{"type":"function_call","call_id":"call_1","name":"probe_state","arguments":"{}"},` +
		`{"type":"function_call_output","call_id":"call_1","output":"ok"}]}`
}

func saveShale(t *testing.T, u http.Handler) {
	t.Helper()
	srv := httptest.NewServer(u)
	t.Cleanup(srv.Close)
	if err := provider.Save(provider.Provider{ID: "sh", Name: "Shale", Key: "k", Models: []string{"shale-0.6"}, Responses: srv.URL + "/v1"}); err != nil {
		t.Fatal(err)
	}
}

// reasoningOfInput is the input's reasoning item naming id.
func reasoningOfInput(t *testing.T, input []map[string]any, id string) map[string]any {
	t.Helper()
	for _, it := range input {
		if it["type"] == "reasoning" {
			if n, _ := it["id"].(string); n == id {
				return it
			}
		}
	}
	t.Fatalf("no reasoning item %s in %v", id, input)
	return nil
}

// textParts is the reasoning_text parts of a reasoning item's content.
func textParts(it map[string]any) []string {
	var out []string
	c, _ := it["content"].([]any)
	for _, p := range c {
		pm, _ := p.(map[string]any)
		if t, _ := pm["type"].(string); t == "reasoning_text" {
			s, _ := pm["text"].(string)
			out = append(out, s)
		}
	}
	return out
}

// A turn's reasoning goes back to the upstream that wrote it as the text
// it wrote, streamed: the item the client holds — a summary alone, no
// text, nothing sealed — is answered with its summary as reasoning_text;
// an item with its text already keeps it once; one that rides a seal goes
// as it came, the seal unread; and one with no text to give carries none
// put in for it.
func TestOwnReasoningTextReplayedToItsUpstream(t *testing.T) {
	fresh(t)
	u := &shaleish{}
	saveShale(t, u)
	body := `{"model":"sh/shale-0.6","stream":true,"store":false,"reasoning":{"effort":"high"},"input":[{"type":"message","role":"user","content":[{"type":"input_text","text":"count the lines"}]}]}`
	s := New()
	rec := codexPostTo(s, body)
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	done, _ := clientReasoning(t, rec.Body.String())
	if len(done) != 1 {
		t.Fatalf("%d reasoning items done: %s", len(done), rec.Body)
	}
	stored, _ := json.Marshal(done[0])
	assertResendable(t, done[0], "counting the lines")

	turn := `{"type":"reasoning","id":"rs_own1","summary":[],"content":[{"type":"reasoning_text","text":"already there"}],"encrypted_content":"shaleseal0000000000000000000000000"},` +
		`{"type":"reasoning","id":"rs_sealed1","summary":[{"type":"summary_text","text":"a summary"}],"encrypted_content":"shaleseal2000000000000000000000000"},` +
		`{"type":"reasoning","id":"rs_bare1","summary":[]}`
	rec = codexPostTo(s, shaleTurn(string(stored)+","+turn))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "OK") {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	got := u.asked()
	if len(got) != 2 {
		t.Fatalf("the upstream was asked %d times", len(got))
	}
	back := reasoningOfInput(t, got[1], "rs_shale1")
	if parts := textParts(back); len(parts) != 1 || parts[0] != "counting the lines" {
		t.Errorf("the replayed item's reasoning_text %v, want [counting the lines]", parts)
	}
	if enc, _ := back["encrypted_content"].(string); enc != "" {
		t.Errorf("the replayed item grew a seal: %q", enc)
	}
	own := reasoningOfInput(t, got[1], "rs_own1")
	if parts := textParts(own); len(parts) != 1 || parts[0] != "already there" {
		t.Errorf("an item with its text was given it again: %v", parts)
	}
	sealed := reasoningOfInput(t, got[1], "rs_sealed1")
	if parts := textParts(sealed); len(parts) != 0 {
		t.Errorf("a summary riding a seal was sent as reasoning_text: %v", parts)
	}
	if enc, _ := sealed["encrypted_content"].(string); enc != "shaleseal2000000000000000000000000" {
		t.Errorf("the sealed item lost its seal: %v", sealed)
	}
	bare := reasoningOfInput(t, got[1], "rs_bare1")
	if parts := textParts(bare); len(parts) != 0 {
		t.Errorf("an item with no text to give was given one: %v", parts)
	}
}

// The same, a reply that came whole.
func TestOwnReasoningTextReplayedWholeReply(t *testing.T) {
	fresh(t)
	u := &shaleish{}
	saveShale(t, u)
	body := `{"model":"sh/shale-0.6","stream":false,"store":false,"reasoning":{"effort":"high"},"input":[{"type":"message","role":"user","content":[{"type":"input_text","text":"count the lines"}]}]}`
	s := New()
	rec := codexPostTo(s, body)
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var res struct {
		Output []map[string]any `json:"output"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatalf("%v: %s", err, rec.Body)
	}
	var item map[string]any
	for _, it := range res.Output {
		if it["type"] == "reasoning" {
			item = it
		}
	}
	if item == nil {
		t.Fatalf("no reasoning item in the reply: %s", rec.Body)
	}
	assertResendable(t, item, "counting the lines")
	stored, _ := json.Marshal(item)

	rec = codexPostTo(s, shaleTurn(string(stored)))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "OK") {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	got := u.asked()
	if len(got) != 2 {
		t.Fatalf("the upstream was asked %d times", len(got))
	}
	back := reasoningOfInput(t, got[1], "rs_shale1")
	if parts := textParts(back); len(parts) != 1 || parts[0] != "counting the lines" {
		t.Errorf("the replayed item's reasoning_text %v, want [counting the lines]", parts)
	}
}

// An upstream outside the seal-readers that refuses the text all the same
// — a relay in front of OpenAI serving one of its models under another
// host, the client having asked for no seals — is asked once more without
// the item magpie gave text, and is not offered it again: the next turn
// goes as it did before the offer.
func TestOfferedReasoningTextWithdrawnWhereRefused(t *testing.T) {
	fresh(t)
	u := &openaiStrict{}
	srv := httptest.NewServer(u)
	t.Cleanup(srv.Close)
	if err := provider.Save(provider.Provider{ID: "ar", Name: "AgentRouter", Key: "k", Models: []string{"gpt-6-luna"}, Responses: srv.URL + "/v1"}); err != nil {
		t.Fatal(err)
	}
	s := New()
	// the item as magpie handed it: a summary alone, no text, no seal
	body := `{"model":"ar/gpt-6-luna","stream":true,"store":false,"input":[` +
		`{"type":"message","role":"user","content":[{"type":"input_text","text":"count the lines"}]},` +
		`{"type":"reasoning","id":"rs_made1","status":"completed","summary":[{"type":"summary_text","text":"counting the lines"}]},` +
		`{"type":"function_call","call_id":"call_1","name":"shell","arguments":"{}"},` +
		`{"type":"function_call_output","call_id":"call_1","output":"42"},` +
		`{"type":"message","role":"assistant","content":[{"type":"output_text","text":"42 lines"}]}]}`
	rec := codexPostTo(s, body)
	if rec.Code != 200 || strings.Contains(rec.Body.String(), "array too long") {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	got := u.asked()
	if len(got) != 2 || reasoningTexts(got[0]) != 1 {
		t.Fatalf("asked %d times, want the offered text once: %v", len(got), got)
	}
	if reasoningTexts(got[1]) != 0 {
		t.Errorf("asked again with reasoning text: %v", got[1])
	}
	// the next turn is not offered it again
	rec = codexPostTo(s, body)
	if rec.Code != 200 || strings.Contains(rec.Body.String(), "array too long") {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if got = u.asked(); len(got) != 3 || reasoningTexts(got[2]) != 0 {
		t.Errorf("the offer was made again after the refusal: %d asks", len(got))
	}
}

// The offer is not made where OpenAI's rules hold — on Codex's own sign-in
// above all, whose backend reads only the reasoning it sealed itself
// (#1008, #1411): a summary-only item magpie handed a client is replayed
// to it as it came, asked once more without when the relay turns an
// unsealed item away, and no text of any kind is put in it first.
func TestOfferedReasoningTextNotWhereOpenAIHolds(t *testing.T) {
	codexSignedIn(t)
	u := &relayUpstream{refuse: true}
	srv := httptest.NewServer(u)
	t.Cleanup(srv.Close)
	was := provider.CodexBase
	provider.CodexBase = srv.URL + "/backend-api/codex"
	t.Cleanup(func() { provider.CodexBase = was })
	// the item as magpie handed it: a summary alone, no text, no seal
	body := `{"model":"gpt-6.1-sol","stream":true,"store":false,"input":[` +
		`{"type":"message","role":"user","content":[{"type":"input_text","text":"count the lines"}]},` +
		`{"type":"reasoning","id":"rs_made1","status":"completed","summary":[{"type":"summary_text","text":"counting the lines"}]},` +
		`{"type":"function_call","call_id":"call_1","name":"shell","arguments":"{}"},` +
		`{"type":"function_call_output","call_id":"call_1","output":"42"},` +
		`{"type":"message","role":"assistant","content":[{"type":"output_text","text":"42 lines"}]}]}`
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", CodexPath+"/responses", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer chatgpt-token")
	req.Header.Set("chatgpt-account-id", "acct-1")
	req.Header.Set("session_id", "thread-10761")
	New().Handler().ServeHTTP(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "SUMMARY") {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	got := u.asked()
	if len(got) == 0 {
		t.Fatal("the relay was never asked")
	}
	for i, in := range got {
		if reasoningTexts(in) != 0 {
			t.Errorf("ask %d carried reasoning text where OpenAI's rules hold: %v", i, in)
		}
	}
}

// Azure OpenAI's resource hosts (including cognitiveservices.azure.com and
// services.ai.azure.com), OpenAI subdomains, and providers using the Azure
// preset are all seal-readers: none is offered reasoning_text.
func TestSealReaderCoversOpenAIAndAzureHosts(t *testing.T) {
	for _, host := range []string{
		"chatgpt.com",
		"api.openai.com",
		"eu.api.openai.com",
		"api.x.ai",
		"api.githubcopilot.com",
		"myres.openai.azure.com",
		"myres.cognitiveservices.azure.com",
		"myres.services.ai.azure.com",
	} {
		if replaysReasoningOffered(host) {
			t.Errorf("replaysReasoningOffered(%q) = true, want false", host)
		}
		if replaysReasoning("deepseek-reasoner", host) {
			t.Errorf("replaysReasoning(deepseek-reasoner, %q) = true, want false", host)
		}
	}
	for _, host := range []string{
		"dashscope.aliyuncs.com",
		"ark.cn-beijing.volces.com",
		"127.0.0.1",
	} {
		if !replaysReasoningOffered(host) {
			t.Errorf("replaysReasoningOffered(%q) = false, want true", host)
		}
	}

	fresh(t)
	u := &shaleish{}
	srv := httptest.NewServer(u)
	t.Cleanup(srv.Close)
	if err := provider.Save(provider.Provider{
		ID:        "az",
		Name:      "Azure",
		Preset:    provider.AzurePreset,
		Key:       "k",
		Models:    []string{"gpt-6-luna"},
		Responses: srv.URL + "/openai/v1",
	}); err != nil {
		t.Fatal(err)
	}
	s := New()
	body := `{"model":"az/gpt-6-luna","stream":true,"store":false,"input":[` +
		`{"type":"message","role":"user","content":[{"type":"input_text","text":"hi"}]},` +
		`{"type":"reasoning","id":"rs_made1","status":"completed","summary":[{"type":"summary_text","text":"thinking"}]},` +
		`{"type":"function_call","call_id":"call_1","name":"shell","arguments":"{}"},` +
		`{"type":"function_call_output","call_id":"call_1","output":"ok"}]}`
	rec := codexPostTo(s, body)
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	got := u.asked()
	if len(got) != 1 {
		t.Fatalf("asked %d times, want 1", len(got))
	}
	if reasoningTexts(got[0]) != 0 {
		t.Errorf("Azure preset provider was offered reasoning_text: %v", got[0])
	}
}
