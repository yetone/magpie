package gateway

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// zyh6036 on X (#9435) has one ChatGPT account: no other to set it beside,
// so a check tells what the backend said of the model that answered and
// nothing else. The model the reply's body names is the one asked for
// whatever answered, so a backend that says none in its headers is told
// as saying none. One request is made.
func TestCheckServedOneAccount(t *testing.T) {
	const created = `data: {"type":"response.created","response":{"id":"r1","model":"gpt-5.5","top_p":0.98}}`
	const metadata = `data: {"type":"response.metadata","headers":{"OpenAI-Model":"gpt-5.2"}}`
	text := `data: {"type":"response.output_text.delta","delta":"` + countTo40() + `"}`
	const done = `data: {"type":"response.completed","response":{"id":"r1","model":"gpt-5.5","top_p":0.98,"usage":{"input_tokens":20,"output_tokens":120}}}`
	for _, c := range []struct {
		name, header string
		spareOff     bool
		events       []string
		status       int
		ok, wrong    bool
		named, moved string
	}{
		{name: "as asked", header: "gpt-5.5", events: []string{created, text, done}, ok: true, named: "gpt-5.5"},
		{name: "another model", header: "gpt-5.2", events: []string{created, text, done}, ok: true, named: "gpt-5.2", moved: "gpt-5.2"},
		{name: "another model, in an event", events: []string{metadata, created, text, done}, ok: true, named: "gpt-5.2", moved: "gpt-5.2"},
		{name: "none said", events: []string{created, text, done}, ok: true},
		{name: "none said, another in the body", events: []string{strings.Replace(created, "gpt-5.5", "gpt-5.2", 1), text, strings.Replace(done, "gpt-5.5", "gpt-5.2", 1)}, ok: true},
		{name: "a wrong answer", header: "gpt-5.5", events: []string{created, strings.Replace(text, "1 2 3", "1 3 2", 1), done}, wrong: true, named: "gpt-5.5"},
		{name: "the only one on", spareOff: true, header: "gpt-5.5", events: []string{created, text, done}, ok: true, named: "gpt-5.5"},
		{name: "refused", header: "gpt-5.5", status: 400},
	} {
		t.Run(c.name, func(t *testing.T) {
			if c.spareOff {
				codexSignedIn(t, "spare@example.com")
				if err := provider.SetLoginOn("codex", "spare@example.com", false); err != nil {
					t.Fatal(err)
				}
			} else {
				codexSignedIn(t)
			}
			asked := make(chan string, 9)
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				b, _ := io.ReadAll(r.Body)
				asked <- r.Header.Get("chatgpt-account-id") + " " + gjson.GetBytes(b, "model").String()
				if c.header != "" {
					w.Header().Set("openai-model", c.header)
				}
				if c.status != 0 {
					w.WriteHeader(c.status)
					io.WriteString(w, `{"error":{"message":"not today"}}`)
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				io.WriteString(w, sse(c.events...))
			}))
			t.Cleanup(up.Close)
			was := provider.CodexBase
			provider.CodexBase = up.URL + "/backend-api/codex"
			t.Cleanup(func() { provider.CodexBase = was })

			res := New().CheckServed(context.Background(), "codex", "gpt-5.5")
			if len(res.Accounts) != 1 {
				t.Fatalf("%+v", res)
			}
			a := res.Accounts[0]
			if a.OK != c.ok || a.Wrong != c.wrong || a.Named != c.named || a.Served != c.moved || a.Moved != (c.moved != "") {
				t.Fatalf("%+v", a)
			}
			if a.Unlike != "" || a.OthersTopP != 0 {
				t.Fatalf("set beside no one: %+v", a)
			}
			if n := len(asked); n != 1 {
				t.Fatalf("%d requests, want one", n)
			}
			if got := <-asked; got != "acct-1 gpt-5.5" {
				t.Fatalf("asked %s", got)
			}
		})
	}
}

// Two accounts on are checked as they were: by the call's record, which
// takes the body's word too, and with no Named.
func TestCheckServedTwoAccountsByTheRecord(t *testing.T) {
	codexSignedIn(t, "spare@example.com")
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		model := "gpt-5.5"
		if r.Header.Get("chatgpt-account-id") == "acct-2" {
			model = "gpt-5.2"
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, sse(
			`data: {"type":"response.created","response":{"id":"r1","model":"`+model+`"}}`,
			`data: {"type":"response.output_text.delta","delta":"`+countTo40()+`"}`,
			`data: {"type":"response.completed","response":{"id":"r1","model":"`+model+`","usage":{"input_tokens":20,"output_tokens":120}}}`))
	}))
	t.Cleanup(up.Close)
	was := provider.CodexBase
	provider.CodexBase = up.URL + "/backend-api/codex"
	t.Cleanup(func() { provider.CodexBase = was })
	res := New().CheckServed(context.Background(), "codex", "gpt-5.5")
	if len(res.Accounts) != 2 {
		t.Fatalf("%+v", res)
	}
	for _, a := range res.Accounts {
		moved := a.Account == "spare@example.com"
		if !a.OK || a.Moved != moved || moved && a.Served != "gpt-5.2" || a.Named != "" {
			t.Errorf("%+v", a)
		}
	}
}

// Over the backend's socket the word is the handshake's.
func TestCheckServedOneAccountOverTheSocket(t *testing.T) {
	codexSignedIn(t)
	socketOn(t)
	f := &fakeSocketBackend{frames: func(socketTurn) []string {
		return []string{
			`{"type":"response.created","response":{"id":"r1","model":"gpt-5.5"}}`,
			`{"type":"response.output_text.delta","delta":"` + countTo40() + `"}`,
			`{"type":"response.completed","response":{"id":"r1","model":"gpt-5.5","usage":{"input_tokens":7,"output_tokens":120}}}`,
		}
	}}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("openai-model", "gpt-5.2")
		f.ServeHTTP(w, r)
	}))
	t.Cleanup(up.Close)
	was := provider.CodexBase
	provider.CodexBase = up.URL + "/backend-api/codex"
	t.Cleanup(func() { provider.CodexBase = was })
	res := New().CheckServed(context.Background(), "codex", "gpt-5.5")
	if posts, sockets := f.counts(); posts != 0 || sockets != 1 {
		t.Fatalf("%d posts, %d sockets", posts, sockets)
	}
	if a := res.Accounts; len(a) != 1 || !a[0].OK || !a[0].Moved || a[0].Named != "gpt-5.2" {
		t.Fatalf("%+v", a)
	}
}

// One account's row is marked from the calls already made, by the
// backend's word alone: its speed has no other's to be set beside.
func TestServedStatsOneAccount(t *testing.T) {
	var recs []usage.Record
	for range 12 {
		recs = append(recs, fastRec("a@example.com", "gpt-5.5", 5, "gpt-5.2"), fastRec("a@example.com", "gpt-5.4", 5, ""))
	}
	got := map[string]string{}
	for _, a := range servedStatsOf("codex", recs).Accounts {
		got[a.Model] = a.Verdict + " " + a.Served
	}
	if got["gpt-5.5"] != "moved gpt-5.2" || got["gpt-5.4"] != " " {
		t.Fatalf("%v", got)
	}
}
