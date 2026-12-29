package gateway

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

const (
	onceLong = 64 << 10 // the name, the id, the signature a request says once
	onceMany = 200      // what goes by it in the same request
	onceMost = 2 << 20  // what a request of a few KB may come to upstream
	oncePNG  = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=="
)

// Each of these requests says one long thing once and names it by a few
// bytes in everything that follows; magpie writes the long thing itself
// out for the upstream, once and for a bounded number of repeats.

// onceUp serves a fake upstream of proto that answers OK, and gives the
// model to ask it by and the length of the longest request it was sent.
func onceUp(t *testing.T, proto provider.Protocol, refuse string) (string, func() int) {
	t.Helper()
	most, calls := 0, 0
	f := &fake{t: t}
	f.refuse = func(b []byte) (int, string) {
		calls++
		most = max(most, len(b))
		if refuse != "" && calls == 1 {
			return 400, refuse
		}
		return 0, ""
	}
	sent := func() int {
		if calls == 0 {
			t.Fatal("the upstream was never asked")
		}
		return most
	}
	switch proto {
	case provider.Chat:
		f.reply = chatSSEReply("OK")
	case provider.Anthropic:
		f.reply = anthropicReply()
	case provider.Responses:
		f.reply = sse(`data: {"type":"response.output_text.delta","item_id":"m1","output_index":0,"content_index":0,"delta":"OK"}`, `data: `+responsesCompleted())
	case provider.Gemini:
		b64Home(t)
		f.reply = `data: {"candidates":[{"content":{"parts":[{"text":"OK"}],"role":"model"},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":5,"candidatesTokenCount":1}}` + "\n\n"
		up := httptest.NewServer(f)
		t.Cleanup(up.Close)
		if err := provider.Save(provider.Provider{ID: "gemini-2", Name: "Gemini 2", Key: "AIza-test", Gemini: up.URL + "/v1beta", Models: []string{"gemini-3.8-flash"}}); err != nil {
			t.Fatal(err)
		}
		return "gemini-2/gemini-3.8-flash", sent
	}
	setup(t, proto, f)
	return "fake/m1", sent
}

// onceAsk is a request of client's API: calls, then results.
type onceAsk struct{ path, head, sep, tail string }

func onceClient(client provider.Protocol, model string) onceAsk {
	switch client {
	case provider.Chat:
		return onceAsk{"/v1/chat/completions", `{"model":"` + model + `","messages":[{"role":"user","content":"x"}`, ",", `]}`}
	case provider.Anthropic:
		return onceAsk{"/v1/messages", `{"model":"` + model + `","max_tokens":10,"messages":[{"role":"user","content":"x"}`, ",", `]}`}
	case provider.Responses:
		return onceAsk{"/v1/responses", `{"model":"` + model + `","input":[{"type":"message","role":"user","content":"x"}`, ",", `]}`}
	}
	return onceAsk{"/v1beta/models/" + model + ":generateContent", `{"contents":[{"role":"user","parts":[{"text":"x"}]}`, ",", `]}`}
}

func (a onceAsk) with(turns ...string) string {
	return a.head + a.sep + strings.Join(turns, a.sep) + a.tail
}

func onceCall(client provider.Protocol, id, name string) string {
	switch client {
	case provider.Chat:
		return fmt.Sprintf(`{"role":"assistant","content":null,"tool_calls":[{"id":%q,"type":"function","function":{"name":%q,"arguments":"{}"}}]}`, id, name)
	case provider.Anthropic:
		return fmt.Sprintf(`{"role":"assistant","content":[{"type":"tool_use","id":%q,"name":%q,"input":{}}]}`, id, name)
	case provider.Responses:
		return fmt.Sprintf(`{"type":"function_call","call_id":%q,"name":%q,"arguments":"{}"}`, id, name)
	}
	return fmt.Sprintf(`{"role":"model","parts":[{"functionCall":{"id":%q,"name":%q,"args":{}}}]}`, id, name)
}

// onceResults is n results of one call, each a small picture.
func onceResults(client provider.Protocol, id string, n int) string {
	var one string
	switch client {
	case provider.Chat:
		one = fmt.Sprintf(`{"role":"tool","tool_call_id":%q,"content":[{"type":"image_url","image_url":{"url":"data:image/png;base64,%s"}}]}`, id, oncePNG)
	case provider.Anthropic:
		one = fmt.Sprintf(`{"type":"tool_result","tool_use_id":%q,"content":[{"type":"image","source":{"type":"base64","media_type":"image/png","data":%q}}]}`, id, oncePNG)
	case provider.Responses:
		one = fmt.Sprintf(`{"type":"function_call_output","call_id":%q,"output":[{"type":"input_image","image_url":"data:image/png;base64,%s"}]}`, id, oncePNG)
	case provider.Gemini:
		one = `{"functionResponse":{"name":"f","response":{"output":"ok"}}}`
	}
	all := strings.TrimSuffix(strings.Repeat(one+",", n), ",")
	switch client {
	case provider.Anthropic:
		return `{"role":"user","content":[` + all + `]}`
	case provider.Gemini:
		return `{"role":"user","parts":[` + all + `]}`
	}
	return all
}

// onceSigned is the ids of n calls that name one kept signature of model's
// provider, and onceSealed of n calls that name one kept reasoning item.
func onceSigned(model string, n int) []string {
	sig := base64.StdEncoding.EncodeToString([]byte(strings.Repeat("s", onceLong*3/4)))
	noteSigner(sig, strings.Split(model, "/")[0])
	return onceIDs(signedID("c", sig), n)
}

func onceSealed(n int) []string {
	item, _ := json.Marshal(map[string]any{"type": "reasoning", "id": "rs_1", "summary": []any{}, "encrypted_content": strings.Repeat("s", onceLong)})
	return onceIDs(reasonedID("c", []json.RawMessage{item}), n)
}

func onceIDs(id string, n int) []string {
	ids := make([]string, n)
	for i := range ids {
		ids[i] = fmt.Sprint("c", i, id[1:])
	}
	return ids
}

func onceCalls(client provider.Protocol, ids []string) []string {
	turns := make([]string, len(ids))
	for i, id := range ids {
		turns[i] = onceCall(client, id, "f")
	}
	return turns
}

func TestSaidOnceIsNotSentForEach(t *testing.T) {
	name := strings.Repeat("a", onceLong)
	const textOnly = `{"error":{"message":"only text tool results are supported"}}`
	try := func(what string, client, up provider.Protocol, refuse, want string, turns func(model string) []string) {
		t.Run(fmt.Sprintf("%s %v to %v", what, client, up), func(t *testing.T) {
			model, sent := onceUp(t, up, refuse)
			ask := onceClient(client, model)
			body := ask.with(turns(model)...)
			if len(body) > 4*onceLong {
				t.Fatalf("a request of %d bytes says it more than once", len(body))
			}
			code, reply := post(t, ask.path, body)
			if code != 200 || !strings.Contains(reply, "OK") {
				t.Fatalf("%d %.300s", code, reply)
			}
			if n := sent(); n > onceMost {
				t.Errorf("a request of %d KB went to the provider as %d KB", len(body)>>10, n>>10)
			} else if want != "" && n < onceLong {
				t.Errorf("the %s wasn't sent at all: %d bytes went to the provider", want, n)
			}
		})
	}
	chat, messages, responses, gemini := provider.Chat, provider.Anthropic, provider.Responses, provider.Gemini

	// a function's name, on each result with a picture that is moved out
	for _, c := range []struct {
		client, up provider.Protocol
		refuse     string
	}{
		{chat, chat, ""}, {responses, chat, ""}, {messages, chat, textOnly},
		{messages, responses, textOnly}, {chat, messages, textOnly}, {responses, gemini, textOnly},
	} {
		try("name", c.client, c.up, c.refuse, "", func(string) []string {
			return []string{onceCall(c.client, "c1", name), onceResults(c.client, "c1", onceMany)}
		})
	}
	// and on each result with no id, which Gemini wants a name on
	try("name without an id", messages, gemini, "", "", func(string) []string {
		return []string{onceCall(messages, "", name), onceResults(messages, "", onceMany)}
	})
	// the signature in a nameless call's id, on what answers the next call
	enc := base64.RawURLEncoding.EncodeToString([]byte(strings.Repeat("s", onceLong*3/4)))
	try("nameless", chat, chat, "", "", func(string) []string {
		return []string{fmt.Sprintf(`{"role":"assistant","content":null,"tool_calls":[{"id":%q,"type":"function","function":{"name":"","arguments":"{}"}},{"id":"c1","type":"function","function":{"name":"f","arguments":"{}"}}]}`,
			"x"+sigMark+strconv.Itoa(len(enc))+sigEnd+enc), onceResults(chat, "c1", onceMany)}
	})
	for _, client := range []provider.Protocol{chat, messages, responses, gemini} {
		for _, up := range []provider.Protocol{chat, gemini} {
			try("signature", client, up, "", "signature", func(model string) []string {
				return onceCalls(client, onceSigned(model, onceMany))
			})
		}
		if client != responses {
			try("reasoning", client, responses, "", "reasoning", func(string) []string {
				return onceCalls(client, onceSealed(onceMany))
			})
		}
	}
	try("text signature", chat, gemini, "", "signature", func(model string) []string {
		var turns []string
		for i, id := range onceSigned(model, onceMany) {
			_, mark, _ := strings.Cut(id, sigMark)
			turns = append(turns, fmt.Sprintf(`{"role":"assistant","content":"step %d","reasoning_details":[{"type":"reasoning.encrypted","data":%q,"format":%q,"index":0}]},{"role":"user","content":"go on"}`,
				i, sigMark+mark, textSigFormat))
		}
		return turns
	})
}

// What an agent really sends is written as it was: each call's signature on
// each call, several calls of a reply sharing one included.
func TestSaidOnceOfEachCallIsSent(t *testing.T) {
	model, _ := onceUp(t, provider.Gemini, "")
	r := &Request{}
	var sigs []string
	for i := range 20 {
		sig := base64.StdEncoding.EncodeToString([]byte(strings.Repeat(string(rune('a'+i)), onceLong)))
		noteSigner(sig, strings.Split(model, "/")[0])
		sigs = append(sigs, sig)
		id := signedID("c", sig)
		r.Messages = append(r.Messages, Message{Role: "assistant", Parts: []Part{
			{Kind: ToolCall, ID: fmt.Sprint("a", i, id[1:])}, {Kind: ToolCall, ID: fmt.Sprint("b", i, id[1:])}}})
	}
	unsignCalls(r)
	for i, m := range r.Messages {
		if m.Parts[0].Signature != sigs[i] {
			t.Errorf("the first call of step %d lost its signature", i)
		}
		if a, b := m.Parts[0].ID, m.Parts[1].ID; a != fmt.Sprint("a", i) || b != fmt.Sprint("b", i) {
			t.Errorf("step %d: ids %.40q, %.40q", i, a, b)
		}
	}
}

func TestRecalledReasoningIsNotSentForEach(t *testing.T) {
	think := strings.Repeat("t", onceLong)
	rr := &reasoningRecall{}
	rr.remember("chat", think, []recallCall{{"c1", "f"}})
	rr.keep("messages", recallEntry{think: think, sig: "sig", from: "p", ins: []string{callInput(json.RawMessage(`{}`))}, calls: []recallCall{{"c1", "f"}}})
	list := func(one string) string { return strings.TrimSuffix(strings.Repeat(one+",", onceMany), ",") }
	for what, out := range map[string][]byte{
		"chat":     recallInto(rr, "chat", []byte(`{"model":"m","messages":[`+list(onceCall(provider.Chat, "c1", "f"))+`]}`)),
		"messages": recallThinkingInto(rr, "messages", "p", []byte(`{"model":"m","messages":[`+list(onceCall(provider.Anthropic, "c1", "f"))+`]}`)),
	} {
		if n := strings.Count(string(out), think); n < 2 || len(out) > onceMost {
			t.Errorf("%s: reasoning of %d KB is in the request %d times, %d KB of it", what, onceLong>>10, n, len(out)>>10)
		}
		if !json.Valid(out) {
			t.Errorf("%s: no JSON", what)
		}
	}
}

func TestCopilotOpaqueIsNotSentForEach(t *testing.T) {
	fresh(t)
	p := provider.Provider{ID: "copilot", Account: &provider.Account{Agent: "copilot", User: "u"}}
	opaque := strings.Repeat("o", onceLong)
	keepOpaque("u", "copilot/gemini-3.8-flash", "c1", opaque)
	calls := strings.TrimSuffix(strings.Repeat(onceCall(provider.Chat, "c1", "f")+",", onceMany), ",")
	out := withCopilotOpaque(p, provider.Chat, []byte(`{"model":"copilot/gemini-3.8-flash","messages":[`+calls+`]}`))
	if n := strings.Count(string(out), opaque); n < 2 || len(out) > onceMost {
		t.Errorf("an opaque of %d KB is in the request %d times, %d KB of it", onceLong>>10, n, len(out)>>10)
	}
}

func TestPictureDescriptionIsNotSentForEach(t *testing.T) {
	s, u := eyed(t)
	const src = "data:image/png;base64," + oncePNG
	text := strings.Repeat("d", onceLong)
	done := make(chan struct{})
	close(done)
	s.sightMu.Lock()
	s.keepSightLocked(sightKey(src), &sight{done: done, text: text, by: "eye", answered: true})
	s.sightMu.Unlock()
	picture := `{"type":"image_url","image_url":{"url":"` + src + `"}}`
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(
		`{"model":"probe/text","messages":[{"role":"user","content":[`+strings.TrimSuffix(strings.Repeat(picture+",", onceMany), ",")+`]}]}`)))
	if rec.Code != 200 {
		t.Fatalf("%d %.300s", rec.Code, rec.Body)
	}
	got := u.sent("text")
	if len(got) != 1 {
		t.Fatalf("the model was asked %d times", len(got))
	}
	if n := strings.Count(got[0], text); n < 2 || len(got[0]) > onceMost {
		t.Errorf("a description of %d KB is in the request %d times, %d KB of it", onceLong>>10, n, len(got[0])>>10)
	}
	if strings.Contains(got[0], oncePNG) {
		t.Error("a model that sees no pictures was sent one")
	}
}

// A Gemini client gives its calls no ids: each result is matched to the
// first call of its name still open. The matching, and the tool loop
// guard's sum of the turn, looked through forty thousand of one name for
// every result.
func TestManyCallsOfOneFunction(t *testing.T) {
	const n = 40000
	model, sent := onceUp(t, provider.Chat, "")
	ask := onceClient(provider.Gemini, model)
	call := `{"functionCall":{"name":"f","args":{}}}`
	body := ask.with(`{"role":"model","parts":[`+strings.TrimSuffix(strings.Repeat(call+",", n), ",")+`]}`, onceResults(provider.Gemini, "", n))
	most := 5 * time.Second
	if raceOn {
		most *= 10
	}
	at := time.Now()
	code, reply := post(t, ask.path, body)
	took := time.Since(at)
	if code != 200 || sent() < len(body)/2 {
		t.Fatalf("%d %.300s", code, reply)
	}
	if t.Logf("%d calls and results in %v", n, took); took > most {
		t.Errorf("%d calls and their results took %v", n, took)
	}
}

// A signature that every other call names is read once from its file, for
// the calls that name no function and for the named ones after them.
func TestKeptSignatureIsReadOnce(t *testing.T) {
	const n = 20000
	b64Home(t)
	signed := signedID("call_1", base64.StdEncoding.EncodeToString(bytes.Repeat([]byte("s"), onceLong)))
	if len(signed) > 200 {
		t.Fatalf("the signature isn't kept: an id of %d bytes", len(signed))
	}
	var chat, items []string
	for range n {
		chat = append(chat, fmt.Sprintf(`{"role":"assistant","tool_calls":[{"id":%q,"type":"function","function":{"name":"","arguments":"{}"}},{"id":%q,"type":"function","function":{"name":"f","arguments":"{}"}}]}`, signed, signed))
		items = append(items, onceCall(provider.Responses, signed, ""), onceCall(provider.Responses, signed, "f"))
	}
	most := time.Second
	if raceOn {
		most *= 10
	}
	for what, f := range map[string]func() []byte{
		"chat":      func() []byte { return namelessChatCallsOut([]byte(`{"messages":[` + strings.Join(chat, ",") + `]}`)) },
		"responses": func() []byte { return namelessItemsOut([]byte(`{"input":[` + strings.Join(items, ",") + `]}`)) },
	} {
		at := time.Now()
		out := f()
		if took := time.Since(at); took > most {
			t.Errorf("%s: %d calls of one signature took %v", what, 2*n, took)
		}
		if got := bytes.Count(out, []byte(signed)); got != n {
			t.Errorf("%s: %d calls are left, want %d", what, got, n)
		}
	}
}

// The tool loop guard reads a turn's results once, whatever they answer:
// their calls, no call at all, or a call that the client says it refused.
func TestLoopGuardReadsResultsOnce(t *testing.T) {
	const n = 40000
	turn := func(id, text func(i int) string) (calls, said []Part) {
		for i := range n {
			calls = append(calls, Part{Kind: ToolCall, ID: "c" + strconv.Itoa(i), Name: "f", Args: json.RawMessage(`{}`)})
			said = append(said, Part{Kind: ToolResult, CallID: id(i), Text: text(i)})
		}
		return calls, said
	}
	own := func(i int) string { return "c" + strconv.Itoa(i) }
	other := func(i int) string { return "o" + strconv.Itoa(i) }
	ok := func(int) string { return "ok" }
	refused := func(int) string { return "unsupported custom tool call: g" }
	for _, x := range []struct {
		name     string
		id, text func(int) string
	}{{"of its calls", own, ok}, {"of no call", other, ok}, {"refused", own, refused}, {"refused, of no call", other, refused}} {
		t.Run(x.name, func(t *testing.T) {
			calls, said := turn(x.id, x.text)
			most := time.Second
			if raceOn {
				most *= 10
			}
			at := time.Now()
			if _, ok := exchangeOf(calls, said); !ok {
				t.Error("no exchange")
			}
			if s := toolRefusal(calls, said); s != "" {
				t.Errorf("a refusal of a tool never called was read: %q", s)
			}
			if took := time.Since(at); took > most {
				t.Errorf("%d results took %v", n, took)
			}
		})
	}
}

// The guard's answer and its log line name a few of the turn's calls, not
// each one, and no name whole that is longer than a name is.
func TestLoopGuardNamesFewCalls(t *testing.T) {
	calls := []Part{{Kind: ToolCall, ID: "a", Name: strings.Repeat("n", onceLong), Args: json.RawMessage(`{"q":1}`)}}
	for i := range 1000 {
		calls = append(calls, Part{Kind: ToolCall, ID: fmt.Sprint("b", i), Name: "read", Args: json.RawMessage(`{"q":2}`)})
	}
	l := toolLoop{turns: 9, calls: calls}
	for what, s := range map[string]string{"notice": l.notice(langEN), "why": l.why()} {
		if len(s) > 4<<10 {
			t.Errorf("%s of %d calls is %d bytes long", what, len(calls), len(s))
		}
	}
	l.calls = calls[1:3]
	if got, want := l.called(), `read {"q":2}; read {"q":2}`; got != want {
		t.Errorf("two calls are named %q, want %q", got, want)
	}
}

// What a turn sums to: its calls, each with the results of its id in their
// order, and the results of no call.
func TestLoopGuardMatchesResults(t *testing.T) {
	call := func(id, name string) Part { return Part{Kind: ToolCall, ID: id, Name: name} }
	result := func(id, text string) Part { return Part{Kind: ToolResult, CallID: id, Text: text} }
	sum := func(calls []Part, said ...Part) uint64 {
		e, ok := exchangeOf(calls, said)
		if !ok {
			t.Fatal("no exchange")
		}
		return e.sum
	}
	fg := []Part{call("1", "f"), call("2", "g")}
	base := sum(fg, result("1", "x"), result("2", "y"))
	for what, same := range map[string]uint64{
		"results in another order": sum(fg, result("2", "y"), result("1", "x")),
		"other ids":                sum([]Part{call("a", "f"), call("b", "g")}, result("a", "x"), result("b", "y")),
	} {
		if same != base {
			t.Errorf("%s: summed apart", what)
		}
	}
	for what, other := range map[string]uint64{
		"each other's results": sum(fg, result("1", "y"), result("2", "x")),
		"one more result":      sum(fg, result("1", "x"), result("1", "x"), result("2", "y")),
		"a result of no call":  sum(fg, result("1", "x"), result("2", "y"), result("3", "z")),
		"no result of one":     sum(fg, result("1", "x"), result("3", "y")),
		"both results to one":  sum(fg, result("1", "x"), result("1", "y")),
	} {
		if other == base {
			t.Errorf("%s: summed the same", what)
		}
	}
	// the results of one id in their order, whether of a call or of none
	for _, id := range []string{"1", "3"} {
		if sum(fg, result(id, "x"), result(id, "y")) == sum(fg, result(id, "y"), result(id, "x")) {
			t.Errorf("two results of %s: their order isn't summed", id)
		}
	}
	if sum(fg, result("3", "x"), result("4", "y")) != sum(fg, result("4", "y"), result("3", "x")) {
		t.Error("two results of no call: their order is summed")
	}
}

// The results of calls made with ids of their own, without, and out of
// order are each matched to their call.
func TestResultsFindTheirCalls(t *testing.T) {
	r, err := parseGemini([]byte(`{"contents":[{"role":"user","parts":[{"text":"x"}]},
		{"role":"model","parts":[{"functionCall":{"name":"f","args":{"n":1}}},{"functionCall":{"id":"own","name":"f","args":{"n":2}}},{"functionCall":{"name":"f","args":{"n":3}}},{"functionCall":{"name":"g","args":{}}}]},
		{"role":"user","parts":[{"functionResponse":{"id":"own","name":"f","response":{"output":"2"}}},{"functionResponse":{"name":"f","response":{"output":"1"}}},{"functionResponse":{"name":"g","response":{"output":"g"}}},{"functionResponse":{"name":"f","response":{"output":"3"}}},{"functionResponse":{"name":"f","response":{"output":"again"}}}]},
		{"role":"model","parts":[{"functionCall":{"id":"own","name":"f","args":{"n":4}}}]},
		{"role":"user","parts":[{"functionResponse":{"name":"f","response":{"output":"4"}}}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	var calls, results []string
	for _, m := range r.Messages {
		for _, p := range m.Parts {
			switch p.Kind {
			case ToolCall:
				calls = append(calls, p.ID)
			case ToolResult:
				results = append(results, p.CallID)
			}
		}
	}
	if len(calls) != 5 || len(results) != 6 {
		t.Fatalf("calls %q, results %q", calls, results)
	}
	want := []string{"own", calls[0], calls[3], calls[2], calls[2], "own"}
	if !slices.Equal(results, want) {
		t.Errorf("results of %q, want %q", results, want)
	}
}
