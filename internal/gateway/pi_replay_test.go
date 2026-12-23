package gateway

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// kimiCache answers as Kimi K3 does on Chat: it thinks before it says
// anything, so a reply held to a few tokens is cut with only reasoning in it.
type kimiCache struct {
	mu   sync.Mutex
	keys []string
	sent []map[string]any
}

func (k *kimiCache) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var body map[string]any
	json.NewDecoder(r.Body).Decode(&body)
	k.mu.Lock()
	k.keys = append(k.keys, strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
	k.sent = append(k.sent, body)
	k.mu.Unlock()
	w.Header().Set("Content-Type", "text/event-stream")
	thought := `data: {"id":"c1","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"role":"assistant","reasoning_content":"let"}}]}`
	if body["max_completion_tokens"] == 1.0 || body["max_tokens"] == 1.0 {
		io.WriteString(w, sse(thought,
			`data: {"id":"c1","object":"chat.completion.chunk","choices":[{"index":0,"delta":{},"finish_reason":"length"}],"usage":{"prompt_tokens":30000,"completion_tokens":1,"prompt_tokens_details":{"cached_tokens":29990},"completion_tokens_details":{"reasoning_tokens":1}}}`,
			`data: [DONE]`))
		return
	}
	io.WriteString(w, sse(thought,
		`data: {"id":"c1","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"content":"done"}}]}`,
		`data: {"id":"c1","object":"chat.completion.chunk","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":30000,"completion_tokens":90}}`,
		`data: [DONE]`))
}

// piKimi serves Kimi K3 at Moonshot's own host, with keys, and gives a
// server whose requests to it reach v.
func piKimi(t *testing.T, v http.Handler, routing, affinity string, keys ...string) *Server {
	t.Helper()
	fresh(t)
	up := httptest.NewServer(v)
	t.Cleanup(up.Close)
	addr := up.Listener.Addr().String()
	p := provider.Provider{ID: "moonshot", Name: "Kimi", Preset: "moonshot", Key: keys[0], Models: []string{"kimi-k3"}, Chat: "http://api.moonshot.ai/v1", Routing: routing, Affinity: affinity}
	for _, k := range keys[1:] {
		p.Keys = append(p.Keys, provider.KeyAccount{Key: k})
	}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	s := New()
	s.client = &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, addr)
	}}}
	return s
}

// piKimiAsk is a turn of Pi's; more is what else it asks, a comma before.
func piKimiAsk(more string) string {
	return `{"model":"moonshot/kimi-k3","stream":true,"stream_options":{"include_usage":true},"messages":[{"role":"system","content":"You are pi."},{"role":"user","content":"hi"}],"tools":[{"type":"function","function":{"name":"read","description":"Read a file","parameters":{"type":"object","properties":{"path":{"type":"string"}},"required":["path"]}}}]` + more + `}`
}

// piOneToken is all Pi's cache warming changes in the request it sends
// again (pi-ai's cache-warming.js).
const piOneToken = `,"max_completion_tokens":1`

// Pi's keep-alive replay of a Kimi turn costs one token: it reaches
// Moonshot once, still asking for one, though its reply is all reasoning
// and empty, and with the prompt the turn's request had, on its key, so it
// reads the cache that turn wrote. A replay whose limit is raised, or that
// is asked again for more room, is a turn the user pays for (fysly on X,
// whose Pi is told Kimi K3 is cached for five minutes).
func TestPiReplayOfKimiCostsOneToken(t *testing.T) {
	for _, c := range []struct{ name, effort string }{
		{"at a level", `,"reasoning_effort":"high"`},
		{"with none named", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			k := &kimiCache{}
			s := piKimi(t, k, "", "", "k1")
			if code, body := postAs(t, s, "pi-1", piKimiAsk(c.effort)); code != 200 || !strings.Contains(body, "done") {
				t.Fatalf("the turn: %d %s", code, body)
			}
			for range 2 {
				// answered, with the usage Pi reads what the replay cost from
				if code, body := postAs(t, s, "pi-1", piKimiAsk(c.effort+piOneToken)); code != 200 || !strings.Contains(body, `"cached_tokens":29990`) {
					t.Fatalf("a replay: %d %s", code, body)
				}
			}
			if !reflect.DeepEqual(k.keys, []string{"k1", "k1", "k1"}) {
				t.Fatalf("a turn and two replays reached Kimi on %v, want once each on k1", k.keys)
			}
			turn := k.sent[0]
			for _, replay := range k.sent[1:] {
				limit := replay["max_completion_tokens"]
				if limit == nil {
					limit = replay["max_tokens"]
				}
				if limit != 1.0 {
					t.Errorf("the replay asks for %v tokens, want 1", limit)
				}
				for _, f := range []string{"model", "messages", "tools", "reasoning_effort", "thinking"} {
					if !reflect.DeepEqual(replay[f], turn[f]) {
						t.Errorf("the replay's %s is %v, the turn's %v: its cache isn't read", f, replay[f], turn[f])
					}
				}
			}
		})
	}
}

// With keys asked in turn a conversation's next message goes to the next
// key, and so does the replay of the message before it, so what the replay
// keeps is never read: Pi is told no lifetime there. A conversation kept to
// its key for the session has its replays there too.
func TestPiReplayWithKeysInTurn(t *testing.T) {
	for _, c := range []struct {
		name, affinity string
		same           bool
	}{
		{"by turn", "", false},
		{"for the session", provider.AffinitySession, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			k := &kimiCache{}
			s := piKimi(t, k, provider.Rotate, c.affinity, "k1", "k2")
			postAs(t, s, "pi-1", piKimiAsk(""))
			postAs(t, s, "pi-1", piKimiAsk(piOneToken))
			if len(k.keys) != 2 || (k.keys[0] == k.keys[1]) != c.same {
				t.Errorf("a turn and its replay went to %v, want the same key: %v", k.keys, c.same)
			}
		})
	}
}

// What a group asks through in turn, a group in it or a member's own keys,
// takes a conversation's replay to another key only where the group asked
// lets it move at each turn. By default it stays with the key that cached
// it, so there Pi is told the lifetime (piMemberGoesRound; #11199).
func TestPiReplayOfAMemberInTurn(t *testing.T) {
	for _, member := range []string{"moonshot/kimi-k3", "group/inner"} {
		for _, c := range []struct {
			affinity string
			same     bool
		}{
			{"", true},
			{provider.AffinitySession, true},
			{provider.AffinityTurn, false},
			{provider.AffinityOff, false},
		} {
			t.Run(member+" "+c.affinity, func(t *testing.T) {
				k := &kimiCache{}
				s := piKimi(t, k, provider.Rotate, "", "k1", "k2")
				if member == "group/inner" {
					// two providers of one key each, in turn
					for i, key := range []string{"k1", "k2"} {
						id := []string{"moonshot", "second"}[i]
						if err := provider.Save(provider.Provider{ID: id, Name: id, Preset: "moonshot", Key: key, Models: []string{"kimi-k3"}, Chat: "http://api.moonshot.ai/v1"}); err != nil {
							t.Fatal(err)
						}
					}
					if err := provider.SaveGroup(provider.Group{ID: "inner", Name: "inner", Members: []string{"moonshot/kimi-k3", "second/kimi-k3"}, Routing: provider.Rotate}); err != nil {
						t.Fatal(err)
					}
				}
				if err := provider.SaveGroup(provider.Group{ID: "outer", Name: "outer", Members: []string{member}, Routing: provider.Ordered, Affinity: c.affinity}); err != nil {
					t.Fatal(err)
				}
				ask := func(more string) {
					t.Helper()
					if code, body := postAs(t, s, "pi-1", strings.Replace(piKimiAsk(more), "moonshot/kimi-k3", "group/outer", 1)); code != 200 {
						t.Fatalf("%d %s", code, body)
					}
				}
				ask("")
				ask(piOneToken)
				if len(k.keys) != 2 || (k.keys[0] == k.keys[1]) != c.same {
					t.Errorf("a turn and its replay went to %v, want the same key: %v", k.keys, c.same)
				}
			})
		}
	}
}
