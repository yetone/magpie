package gateway

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// countTo40 is the count a served check asks for, as an answer.
func countTo40() string {
	var nums []string
	for i := 1; i <= relayCountTo; i++ {
		nums = append(nums, strconv.Itoa(i))
	}
	return strings.Join(nums, " ")
}

// The ChatGPT backend names the model that ran a turn in its
// openai-model header, as Codex reads it, while the reply's body names
// the model asked for. A turn moved to another model is recorded as
// served by that one, whether the header came on the HTTP reply or in a
// stream event's headers; one the header says ran as asked is no swap.
func TestChatGPTMovedTurnRecordedAsServed(t *testing.T) {
	created := `data: {"type":"response.created","response":{"id":"r1","model":"gpt-5.5"}}`
	text := `data: {"type":"response.output_text.delta","delta":"pong"}`
	done := `data: {"type":"response.completed","response":{"id":"r1","model":"gpt-5.5","usage":{"input_tokens":7,"output_tokens":1}}}`
	for _, c := range []struct {
		name, header string
		events       []string
		served       string
	}{
		{"http header", "gpt-5.2", []string{created, text, done}, "gpt-5.2"},
		{"x- header", "", []string{created, text, done}, "gpt-5.2"},
		{"metadata event", "", []string{`data: {"type":"response.metadata","headers":{"OpenAI-Model":"gpt-5.2"}}`, created, text, done}, "gpt-5.2"},
		{"response headers", "", []string{`data: {"type":"response.created","response":{"id":"r1","model":"gpt-5.5","headers":{"openai-model":"gpt-5.2"}}}`, text, done}, "gpt-5.2"},
		{"as asked", "gpt-5.5", []string{created, text, done}, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			setup(t, provider.Chat, &fake{t: t})
			chatgpt(t, func(w http.ResponseWriter, r *http.Request) {
				io.ReadAll(r.Body)
				if c.header != "" {
					w.Header().Set("openai-model", c.header)
				} else if c.name == "x- header" {
					w.Header().Set("x-openai-model", "gpt-5.2")
				}
				w.Header().Set("Content-Type", "text/event-stream")
				io.WriteString(w, sse(c.events...))
			})
			if code, body := codexPost(t, `{"model":"gpt-5.5","stream":true,"input":"ping"}`); code != 200 || !strings.Contains(body, "pong") {
				t.Fatalf("%d %s", code, body)
			}
			r := lastUsage(t)
			moved := r.Served != "" && relayAnother("codex", r.Model, r.Served)
			if c.served == "" && moved || c.served != "" && r.Served != c.served {
				t.Fatalf("recorded served %q for %q, want %q", r.Served, r.Model, c.served)
			}
		})
	}
}

// A header naming another model from somewhere other than the ChatGPT
// backend is not read as the ChatGPT backend's word.
func TestServedHeaderOnlyTheChatGPTBackends(t *testing.T) {
	l := &headerLog{}
	ctx := context.WithValue(context.Background(), headerLogKey{}, l)
	was := provider.CodexBase
	provider.CodexBase = "https://chatgpt.example/backend-api/codex"
	t.Cleanup(func() { provider.CodexBase = was })
	h := http.Header{"Openai-Model": {"gpt-5.2"}}
	try := func(raw string, status int) {
		u, _ := http.NewRequest("POST", raw, nil)
		l.tries = append(l.tries, headerTry{url: u.URL, status: status, got: h})
	}
	try("https://chatgpt.example/backend-api/codex/responses", 200)
	try("https://relay.example/v1/responses", 200)
	if m := chatGPTServed(ctx); m != "" {
		t.Fatalf("a relay's answer read as the backend's: %q", m)
	}
	try("https://chatgpt.example/backend-api/codex/responses", 429)
	try("https://chatgpt.example/backend-api/codex/responses", 200)
	rec := usage.Record{Model: "gpt-5.5", Served: "gpt-5.5"}
	servedFromHeader(ctx, &rec)
	if rec.Served != "gpt-5.2" {
		t.Fatalf("served %q, want the backend's gpt-5.2", rec.Served)
	}
	// the reply's own word on another model stands
	rec = usage.Record{Model: "gpt-5.5", Served: "gpt-5.4-mini"}
	servedFromHeader(ctx, &rec)
	if rec.Served != "gpt-5.4-mini" {
		t.Fatalf("served %q, the body's swap hidden", rec.Served)
	}
}

// A kept socket's handshake named the model of its first turn. A later
// turn on it that asks for another model is not told it was moved to the
// first's (Codex would warn its user so); one on the same model keeps
// what the handshake said.
func TestKeptSocketModelNotSaidOfAnotherModel(t *testing.T) {
	codexSignedIn(t)
	socketOn(t)
	f := &fakeSocketBackend{keep: true}
	f.frames = keptReply(f)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
			w.Header().Set("openai-model", "gpt-5.5")
		}
		f.ServeHTTP(w, r)
	}))
	t.Cleanup(up.Close)
	was := provider.CodexBase
	provider.CodexBase = up.URL + "/backend-api/codex"
	t.Cleanup(func() { provider.CodexBase = was })
	post := func(body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", CodexPath+"/responses", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer chatgpt-token-acct-1")
		req.Header.Set("chatgpt-account-id", "acct-1")
		New().Handler().ServeHTTP(rec, req)
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), "pong") {
			t.Fatalf("%d %s", rec.Code, rec.Body.String())
		}
		return rec
	}
	if got := post(keptTurn("conv-1", "gpt-5.5", userPing)).Header().Get("openai-model"); got != "gpt-5.5" {
		t.Fatalf("first turn's model %q, want the handshake's", got)
	}
	got := post(keptTurn("conv-1", "gpt-5.4", userPing, asstPong, userAgain))
	if f.opened() != 1 {
		t.Fatalf("%d sockets, want the kept one", f.opened())
	}
	if m := got.Header().Get("openai-model"); m != "" {
		t.Fatalf("gpt-5.4's turn told it ran on %q", m)
	}
	if strings.Contains(got.Body.String(), `"openai-model"`) {
		t.Fatalf("gpt-5.4's turn told of the handshake's model: %s", got.Body.String())
	}
	if r := lastUsage(t); r.Served != "" && relayAnother("codex", r.Model, r.Served) {
		t.Fatalf("gpt-5.4's turn recorded as served by %q", r.Served)
	}
}

// fastRec is an answered call of acct on model, written at about tps
// tokens a second.
func fastRec(acct, model string, tps int, served string) usage.Record {
	const out = 300
	return usage.Record{Provider: "codex", ProviderAccount: acct, Model: model, Served: served, Status: 200,
		Output: out, TTFT: 500, FirstReasoning: 500, FirstText: 600, Millis: 500 + int64(out*1000/tps), Reasoning: 12}
}

// The account rows' word is read from the calls already made: an
// account most of whose latest calls the backend moved to another model
// is "moved"; one that writes far slower than the provider's other
// accounts on the same model is "slower", once each side has enough
// calls; too few calls say nothing.
func TestServedStatsVerdicts(t *testing.T) {
	var recs []usage.Record
	for i := range 12 {
		recs = append(recs, fastRec("a@example.com", "gpt-5.5", 60, ""))
		recs = append(recs, fastRec("b@example.com", "gpt-5.5", 62, ""))
		recs = append(recs, fastRec("slow@example.com", "gpt-5.5", 20, ""))
		if i < 3 {
			recs = append(recs, fastRec("few@example.com", "gpt-5.5", 20, ""))
		}
	}
	for i := range 4 {
		served := "gpt-5.5"
		if i > 0 {
			served = "gpt-5.2"
		}
		recs = append(recs, fastRec("moved@example.com", "gpt-5.5", 60, served))
	}
	recs = append(recs, fastRec("a@example.com", "gpt-5.4", 90, ""))
	got := map[string]ServedAccount{}
	res := servedStatsOf("codex", recs)
	for _, a := range res.Accounts {
		got[a.Account+" "+a.Model] = a
	}
	for who, want := range map[string]string{
		"a@example.com gpt-5.5":     "",
		"b@example.com gpt-5.5":     "",
		"slow@example.com gpt-5.5":  "slower",
		"few@example.com gpt-5.5":   "",
		"moved@example.com gpt-5.5": "moved",
		"a@example.com gpt-5.4":     "",
	} {
		a, ok := got[who]
		if !ok || a.Verdict != want {
			t.Errorf("%s: %+v, want %q", who, a, want)
		}
	}
	if m := got["moved@example.com gpt-5.5"]; m.Moved != 3 || m.Served != "gpt-5.2" || m.Latest != 4 {
		t.Errorf("moved: %+v", m)
	}
	if s := got["slow@example.com gpt-5.5"]; s.TPS > 25 || s.Others < 50 || s.SpeedN != 12 || s.OthersN < 24 {
		t.Errorf("slow: %+v", s)
	}
	if len(res.Models) != 2 || res.Models[0] != "gpt-5.5" {
		t.Errorf("models %v", res.Models)
	}
	// one moved call of many is told in the numbers, not as a verdict
	one := []usage.Record{fastRec("x@example.com", "gpt-5.5", 60, "gpt-5.2")}
	for range 9 {
		one = append(one, fastRec("x@example.com", "gpt-5.5", 60, ""))
	}
	if a := servedStatsOf("codex", one).Accounts[0]; a.Verdict != "" || a.Moved != 1 {
		t.Errorf("one moved of ten: %+v", a)
	}
}

// A check's speeds are set beside each other: one far from the others'
// median is unlike them, and with fewer than three none is.
func TestServedCheckUnlikeOthers(t *testing.T) {
	ps := []ServedProbe{{TPS: 60}, {TPS: 58}, {TPS: 20}, {TPS: 120}, {}}
	unlikeOthers(ps)
	if ps[0].Unlike != "" || ps[1].Unlike != "" || ps[2].Unlike != "slower" || ps[3].Unlike != "faster" || ps[4].Unlike != "" {
		t.Fatalf("%+v", ps)
	}
	two := []ServedProbe{{TPS: 60}, {TPS: 20}}
	unlikeOthers(two)
	if two[0].Unlike != "" || two[1].Unlike != "" {
		t.Fatalf("two: %+v", two)
	}
}

// The check asks the model once on each ChatGPT account, pinned to it,
// and says which the backend moved to another model, by its header, and
// which answered the count wrong. One turned off isn't asked.
func TestCheckServedAsksEachAccount(t *testing.T) {
	codexSignedIn(t, "spare@example.com", "third@example.com", "off@example.com")
	// one turned off takes no request, so it isn't asked
	if err := provider.SetLoginOn("codex", "off@example.com", false); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	asked := map[string][]string{}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		acct := r.Header.Get("chatgpt-account-id")
		mu.Lock()
		asked[acct] = append(asked[acct], gjson.GetBytes(b, "model").String())
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		answer := countTo40()
		if acct == "acct-3" {
			answer = "1 2 3 5 8"
		}
		if acct == "acct-2" {
			w.Header().Set("openai-model", "gpt-5.2")
		} else {
			w.Header().Set("openai-model", "gpt-5.5")
		}
		io.WriteString(w, sse(
			`data: {"type":"response.created","response":{"id":"r1","model":"gpt-5.5"}}`,
			`data: {"type":"response.output_text.delta","delta":"`+answer+`"}`,
			`data: {"type":"response.completed","response":{"id":"r1","model":"gpt-5.5","usage":{"input_tokens":20,"output_tokens":120,"output_tokens_details":{"reasoning_tokens":8}}}}`))
	}))
	t.Cleanup(up.Close)
	was := provider.CodexBase
	provider.CodexBase = up.URL + "/backend-api/codex"
	t.Cleanup(func() { provider.CodexBase = was })

	res := New().CheckServed(context.Background(), "codex", "gpt-5.5", "", nil)
	if len(res.Accounts) != 3 {
		t.Fatalf("%+v", res)
	}
	for _, a := range res.Accounts {
		// a wrong count fails the check; a right one passes, moved or not
		if wrong := a.Account == "third@example.com"; a.OK == wrong || a.Wrong != wrong {
			t.Errorf("%s: %+v", a.Account, a)
		}
		if moved := a.Account == "spare@example.com"; a.Moved != moved || moved && a.Served != "gpt-5.2" {
			t.Errorf("%s: moved %v served %q", a.Account, a.Moved, a.Served)
		}
		if a.Reasoning != 8 || a.Output != 120 {
			t.Errorf("%s: reasoning %d output %d", a.Account, a.Reasoning, a.Output)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if len(asked) != 3 || len(asked["acct-1"]) != 1 || len(asked["acct-2"]) != 1 || len(asked["acct-3"]) != 1 {
		t.Fatalf("asked %v, want one call on each account", asked)
	}
	for _, ms := range asked {
		if ms[0] != "gpt-5.5" {
			t.Fatalf("asked %v", asked)
		}
	}
}

// Only the accounts picked are asked, each at the level picked, which is
// what tells a level that answers as another model from one that doesn't
// (噜噜噜~ on Discord: "low-high都会路由到5.6luna，xhigh正常"). One picked out of
// several is told as one alone is: by the backend's word, said or not. An
// account that is off isn't asked, picked or not.
func TestCheckServedPickedAccountsAndLevel(t *testing.T) {
	codexSignedIn(t, "spare@example.com", "third@example.com", "off@example.com")
	if err := provider.SetLoginOn("codex", "off@example.com", false); err != nil {
		t.Fatal(err)
	}
	type call struct{ acct, effort string }
	var mu sync.Mutex
	var asked []call
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		c := call{r.Header.Get("chatgpt-account-id"), gjson.GetBytes(b, "reasoning.effort").String()}
		mu.Lock()
		asked = append(asked, c)
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("openai-model", "gpt-5.5")
		if c.effort == "low" {
			w.Header().Set("openai-model", "gpt-5.2")
		}
		io.WriteString(w, sse(
			`data: {"type":"response.created","response":{"id":"r1","model":"gpt-5.5"}}`,
			`data: {"type":"response.output_text.delta","delta":"`+countTo40()+`"}`,
			`data: {"type":"response.completed","response":{"id":"r1","model":"gpt-5.5","usage":{"input_tokens":20,"output_tokens":120}}}`))
	}))
	t.Cleanup(up.Close)
	was := provider.CodexBase
	provider.CodexBase = up.URL + "/backend-api/codex"
	t.Cleanup(func() { provider.CodexBase = was })

	for _, c := range []struct {
		name, effort string
		pick         []string
		asked        []call
		lone, moved  bool
	}{
		{name: "two at low", effort: "low", pick: []string{"Spare@example.com", "third@example.com", "off@example.com"},
			asked: []call{{"acct-2", "low"}, {"acct-3", "low"}}, moved: true},
		{name: "two at xhigh", effort: "xhigh", pick: []string{"spare@example.com", "third@example.com"},
			asked: []call{{"acct-2", "xhigh"}, {"acct-3", "xhigh"}}},
		{name: "one of three", effort: "low", pick: []string{"third@example.com"},
			asked: []call{{"acct-3", "low"}}, lone: true, moved: true},
		{name: "one of three, as asked", effort: "high", pick: []string{"third@example.com"},
			asked: []call{{"acct-3", "high"}}, lone: true},
		{name: "only one that is off", pick: []string{"off@example.com"}},
		{name: "none", pick: []string{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			mu.Lock()
			asked = nil
			mu.Unlock()
			res := New().CheckServed(context.Background(), "codex", "gpt-5.5", c.effort, c.pick)
			mu.Lock()
			defer mu.Unlock()
			slices.SortFunc(asked, func(a, b call) int { return strings.Compare(a.acct, b.acct) })
			if !slices.Equal(asked, c.asked) {
				t.Fatalf("asked %v, want %v", asked, c.asked)
			}
			if len(res.Accounts) != len(c.asked) || res.Lone != c.lone || res.Effort != c.effort {
				t.Fatalf("%+v", res)
			}
			for _, a := range res.Accounts {
				if !a.OK || a.Moved != c.moved {
					t.Errorf("%+v", a)
				}
				if named := a.Named != ""; named != c.lone {
					t.Errorf("named %q, lone %v", a.Named, c.lone)
				}
			}
		})
	}
}
