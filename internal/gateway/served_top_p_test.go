package gateway

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/klauspost/compress/zstd"
	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/provider"
)

// topPStream is a Responses stream answering text, its response naming
// topP (a JSON value), or none for "".
func topPStream(model, text, topP string) string {
	at := ""
	if topP != "" {
		at = `"top_p":` + topP + `,`
	}
	return sse(
		`data: {"type":"response.created","response":{"id":"r1",`+at+`"model":"`+model+`"}}`,
		`data: {"type":"response.output_text.delta","delta":"`+text+`"}`,
		`data: {"type":"response.completed","response":{"id":"r1",`+at+`"model":"`+model+`","usage":{"input_tokens":20,"output_tokens":120}}}`)
}

// topPBackend stands in for the ChatGPT backend, each account's reply
// naming the top_p says has for it, "acct-3 moved" one served by gpt-5.2.
// The bodies it was sent are asked's.
func topPBackend(t *testing.T, says map[string]string) (asked func() []string) {
	t.Helper()
	var mu sync.Mutex
	var bodies []string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if d, err := decodedBody(&http.Request{Header: r.Header, Body: io.NopCloser(bytes.NewReader(b))}); err == nil && r.Header.Get("Content-Encoding") != "" {
			b, _ = io.ReadAll(d)
		}
		mu.Lock()
		bodies = append(bodies, string(b))
		mu.Unlock()
		acct := r.Header.Get("chatgpt-account-id")
		p, ok := says[acct+" moved"]
		if ok {
			w.Header().Set("openai-model", "gpt-5.2")
		} else {
			p = says[acct]
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, topPStream("gpt-5.5", countTo40(), p))
	}))
	t.Cleanup(up.Close)
	was := provider.CodexBase
	provider.CodexBase = up.URL + "/backend-api/codex"
	t.Cleanup(func() { provider.CodexBase = was })
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		return bodies
	}
}

// topPTold is what a check tells of top_p, as account:its own, the others'.
func topPTold(t *testing.T, res ServedCheckResult) string {
	t.Helper()
	out := map[string]string{}
	for _, a := range res.Accounts {
		if !a.OK {
			t.Fatalf("%+v", a)
		}
		if a.OthersTopP != 0 {
			out[strings.TrimSuffix(a.Account, "@example.com")] = fmt.Sprintf("%v %v", a.TopP, a.OthersTopP)
		}
	}
	return fmt.Sprint(out)
}

// zyh6036 on X (#9435) compares the top_p his ChatGPT accounts' replies
// name. A check tells it of the account that differs from most of the
// others, and of no one when they are alike, too few, or don't agree. One
// reply an account is asked for, as before.
func TestCheckServedSaysAnotherTopP(t *testing.T) {
	for _, c := range []struct {
		name string
		says map[string]string
		want string
	}{
		{"one differs", map[string]string{"acct-1": "1.0", "acct-2": "0.98", "acct-3": "1.0"}, "map[spare:0.98 1]"},
		{"the other way round", map[string]string{"acct-1": "0.98", "acct-2": "1.0", "acct-3": "0.98"}, "map[spare:1 0.98]"},
		{"all alike", map[string]string{"acct-1": "0.98", "acct-2": "0.98", "acct-3": "0.98"}, "map[]"},
		{"two accounts", map[string]string{"acct-1": "1.0", "acct-2": "0.98"}, "map[]"},
		{"none agree", map[string]string{"acct-1": "1.0", "acct-2": "0.98", "acct-3": "0.9"}, "map[]"},
		{"one says none", map[string]string{"acct-1": "1.0", "acct-2": "", "acct-3": "1.0"}, "map[]"},
		{"one can't be read", map[string]string{"acct-1": "1.0", "acct-2": `"0.98"`, "acct-3": "1.0"}, "map[]"},
		{"three, one says none", map[string]string{"acct-1": "1.0", "acct-2": "0.98", "acct-3": "null"}, "map[]"},
		{"one moved to another model", map[string]string{"acct-1": "1.0", "acct-2": "1.0", "acct-3 moved": "0.98"}, "map[]"},
	} {
		t.Run(c.name, func(t *testing.T) {
			spares := []string{"spare@example.com", "third@example.com"}
			codexSignedIn(t, spares[:len(c.says)-1]...)
			asked := topPBackend(t, c.says)
			res := New().CheckServed(context.Background(), "codex", "gpt-5.5", "", nil)
			if len(res.Accounts) != len(c.says) || len(asked()) != len(c.says) {
				t.Fatalf("%d accounts, %d requests, want %d", len(res.Accounts), len(asked()), len(c.says))
			}
			if got := topPTold(t, res); got != c.want {
				t.Fatalf("told %s, want %s", got, c.want)
			}
		})
	}
}

// The turn over the backend's socket is read as one over HTTP is.
func TestCheckServedTopPOverTheSocket(t *testing.T) {
	codexSignedIn(t, "spare@example.com", "third@example.com")
	socketOn(t)
	f := &fakeSocketBackend{frames: func(turn socketTurn) []string {
		p := "1.0"
		if turn.header.Get("chatgpt-account-id") == "acct-2" {
			p = "0.98"
		}
		return []string{
			`{"type":"response.created","response":{"id":"r1","model":"gpt-5.5","top_p":` + p + `}}`,
			`{"type":"response.output_text.delta","delta":"` + countTo40() + `"}`,
			`{"type":"response.completed","response":{"id":"r1","model":"gpt-5.5","top_p":` + p + `,"usage":{"input_tokens":7,"output_tokens":120}}}`,
		}
	}}
	up := httptest.NewServer(f)
	t.Cleanup(up.Close)
	was := provider.CodexBase
	provider.CodexBase = up.URL + "/backend-api/codex"
	t.Cleanup(func() { provider.CodexBase = was })
	res := New().CheckServed(context.Background(), "codex", "gpt-5.5", "", nil)
	if posts, sockets := f.counts(); posts != 0 || sockets != 3 {
		t.Fatalf("%d posts, %d sockets", posts, sockets)
	}
	if got := topPTold(t, res); got != "map[spare:0.98 1]" {
		t.Fatalf("told %s", got)
	}
}

// A top_p in the user's own fields for the provider goes out on the
// check's requests too, and a reply to one says it back: none is compared.
func TestCheckServedNotWhereTheRequestNamesTopP(t *testing.T) {
	codexSignedIn(t, "spare@example.com", "third@example.com")
	os.MkdirAll(filepath.Dir(provider.Path()), 0o700)
	if err := os.WriteFile(provider.Path(), []byte(`{"providers":[{"id":"codex","extraBody":{"top_p":0.98}}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	provider.ForgetAccounts()
	asked := topPBackend(t, map[string]string{"acct-1": "1.0", "acct-2": "0.98", "acct-3": "1.0"})
	res := New().CheckServed(context.Background(), "codex", "gpt-5.5", "", nil)
	for _, b := range asked() {
		if gjson.Get(b, "top_p").Num != 0.98 {
			t.Fatalf("sent without the user's top_p: %s", b)
		}
	}
	for _, a := range res.Accounts {
		if !a.OK || a.TopP != 0 || a.OthersTopP != 0 {
			t.Errorf("%s: %+v", a.Account, a)
		}
	}
}

// Only the ChatGPT backend's answer is heard, the last one it gave, and
// not one to a request that names a top_p itself or can't be read.
func TestTopPHeard(t *testing.T) {
	was := provider.CodexBase
	provider.CodexBase = "https://chatgpt.example/backend-api/codex"
	t.Cleanup(func() { provider.CodexBase = was })
	const backend, relay = "https://chatgpt.example/backend-api/codex/responses", "https://relay.example/v1/responses"
	const turn, own = `{"model":"gpt-5.5","stream":true,"input":"hi"}`, `{"model":"gpt-5.5","stream":true,"top_p":0.98,"input":"hi"}`
	type answer struct {
		to, body, enc string
		status        int
		says          string
	}
	for _, c := range []struct {
		name string
		got  []answer
		want float64
	}{
		{"the backend's", []answer{{backend, turn, "", 200, "0.98"}}, 0.98},
		{"the backend's, packed", []answer{{backend, turn, "zstd", 200, "0.98"}}, 0.98},
		{"another provider's", []answer{{relay, turn, "", 200, "0.98"}}, 0},
		{"another's after the backend's", []answer{{backend, turn, "", 200, "0.98"}, {relay, turn, "", 200, "0.9"}}, 0},
		{"the last of two", []answer{{backend, turn, "", 200, "0.98"}, {backend, turn, "", 200, "1.0"}}, 1},
		{"an error in between", []answer{{backend, turn, "", 429, "0.98"}, {backend, turn, "", 200, "1.0"}}, 1},
		{"its own top_p", []answer{{backend, own, "", 200, "0.98"}}, 0},
		{"its own top_p, packed", []answer{{backend, own, "zstd", 200, "0.98"}}, 0},
		{"a request that can't be read", []answer{{backend, turn, "br", 200, "0.98"}}, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := &topPHearing{}
			for _, a := range c.got {
				b := []byte(a.body)
				if a.enc == "zstd" {
					w, _ := zstd.NewWriter(nil)
					b = w.EncodeAll(b, nil)
				}
				req, _ := http.NewRequest("POST", a.to, bytes.NewReader(b))
				if a.enc != "" {
					req.Header.Set("Content-Encoding", a.enc)
				}
				res := &http.Response{StatusCode: a.status, Body: io.NopCloser(strings.NewReader(topPStream("gpt-5.5", "hi", a.says)))}
				h.answered(req, res)
				if got, err := io.ReadAll(res.Body); err != nil || string(got) != topPStream("gpt-5.5", "hi", a.says) {
					t.Fatalf("the reply was changed: %v %s", err, got)
				}
			}
			if got := h.topP(); got != c.want {
				t.Fatalf("heard %v, want %v", got, c.want)
			}
		})
	}
	for raw, want := range map[string]float64{
		"": 0, "null": 0, `"0.98"`: 0, "0": 0, "-1": 0, "1.5": 0, "{}": 0, "0.98": 0.98, "1": 1, "1.0": 1,
	} {
		h := &topPHearing{}
		req, _ := http.NewRequest("POST", backend, strings.NewReader(turn))
		res := &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(topPStream("gpt-5.5", "hi", raw)))}
		h.answered(req, res)
		io.ReadAll(res.Body)
		if got := h.topP(); got != want {
			t.Errorf("%q: %v, want %v", raw, got, want)
		}
	}
	// a reply past what is kept is passed on whole, and is not known
	h := &topPHearing{}
	req, _ := http.NewRequest("POST", backend, strings.NewReader(turn))
	big := `data: {"type":"x","pad":"` + strings.Repeat("a", topPReplyMost) + "\"}\n\n" + topPStream("gpt-5.5", "hi", "0.98")
	res := &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(big))}
	h.answered(req, res)
	if got, err := io.ReadAll(res.Body); err != nil || string(got) != big {
		t.Fatalf("a big reply was changed: %d of %d, %v", len(got), len(big), err)
	}
	if got := h.topP(); got != 0 || len(h.last.got) > topPReplyMost {
		t.Fatalf("heard %v of a reply past what is kept, %d kept", got, len(h.last.got))
	}
}

// Another provider's call through the gateway is not heard, though its
// reply names a top_p.
func TestTopPOnlyTheChatGPTBackends(t *testing.T) {
	setup(t, provider.Responses, &fake{t: t, reply: topPStream("m1", "pong", "0.98"), ctype: "text/event-stream"})
	hear := &topPHearing{}
	part, rec := New().relayCallRec(context.Background(), "fake/m1", "ping", "", false, "", hear)
	if !part.OK || rec == nil || rec.Provider != "fake" {
		t.Fatalf("%+v %+v", part, rec)
	}
	if got := hear.topP(); got != 0 {
		t.Fatalf("heard %v of another provider's", got)
	}
}

// No other call's replies are looked at: what a call's answers are told
// to is there for a check's alone.
func TestTopPNotHeardOnOrdinaryCalls(t *testing.T) {
	var l *headerLog
	headerLogged(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { l = headerLogOf(r.Context()) })).
		ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", "/v1/responses", strings.NewReader("{}")))
	if l == nil || l.hear != nil {
		t.Fatalf("an ordinary call's replies are heard: %+v", l)
	}
}

// What is told of what a check heard: an account unlike more than half of
// the others at its tier and effort, three naming a top_p.
func TestTellTopP(t *testing.T) {
	at := func(name string, p float64) ServedProbe {
		return ServedProbe{Account: name, TopP: p, tier: "default", effort: "high"}
	}
	low, fast := at("b", 0.98), at("b", 0.98)
	low.effort, fast.tier = "low", "priority"
	for _, c := range []struct {
		name string
		ps   []ServedProbe
		want string
	}{
		{"one differs", []ServedProbe{at("a", 1), at("b", 0.98), at("c", 1)}, "map[b:1]"},
		{"two of five", []ServedProbe{at("a", 1), at("b", 0.98), at("c", 1), at("d", 1), at("e", 0.98)}, "map[b:1 e:1]"},
		{"two and two", []ServedProbe{at("a", 1), at("b", 0.98), at("c", 1), at("d", 0.98)}, "map[]"},
		{"all alike", []ServedProbe{at("a", 0.98), at("b", 0.98), at("c", 0.98)}, "map[]"},
		{"each its own", []ServedProbe{at("a", 1), at("b", 0.98), at("c", 0.9)}, "map[]"},
		{"half of the others", []ServedProbe{at("a", 1), at("b", 1), at("c", 0.98), at("d", 0.9), at("e", 0.8)}, "map[]"},
		{"another effort", []ServedProbe{at("a", 1), low, at("c", 1)}, "map[]"},
		{"another tier", []ServedProbe{at("a", 1), fast, at("c", 1)}, "map[]"},
		{"two known", []ServedProbe{at("a", 1), at("b", 0.98), at("c", 0)}, "map[]"},
		{"none", nil, "map[]"},
	} {
		t.Run(c.name, func(t *testing.T) {
			tellTopP(c.ps)
			got := map[string]float64{}
			for _, p := range c.ps {
				if p.OthersTopP != 0 {
					got[p.Account] = p.OthersTopP
				}
			}
			if fmt.Sprint(got) != c.want {
				t.Fatalf("told %v, want %s", got, c.want)
			}
		})
	}
}
