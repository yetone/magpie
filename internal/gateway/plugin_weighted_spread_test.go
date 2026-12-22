package gateway

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/routes"
	"github.com/yetone/magpie/internal/testenv"
)

// gaubeebangeel on X: Open Design's accounts routed by weight, every
// one weighted alike, and one account took every request while the
// others sat idle. A conversation kept on an account for its cache is
// charged to it (weightedKept), and only new conversations made the share
// up: one long conversation stayed on its first account for good. Now its
// new turn goes to the round's pick once its account has run more than
// weightSlack requests further over its share; within a turn it stays,
// and conversations that keep the share between them keep their caches.
func TestPluginWeightedSpreadsConversations(t *testing.T) {
	bun := testenv.Bun(t)
	fresh(t)
	t.Setenv("MAGPIE_BUN", bun)
	t.Setenv("FAKE_ID", "opendesign")
	t.Cleanup(plugin.Settle)

	var mu sync.Mutex
	var tried []string
	up := testenv.FakeVendor(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.ReadAll(r.Body)
		who := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer fresh-r-")
		mu.Lock()
		tried = append(tried, who)
		mu.Unlock()
		// the vendor read most of the prompt from its cache, as Open
		// Design's prefix cache does on a conversation going on
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, `data: {"id":"c","object":"chat.completion.chunk","model":"fake-1","choices":[{"index":0,"delta":{"role":"assistant","content":"ok"},"finish_reason":null}]}`+"\n\n")
		fmt.Fprint(w, `data: {"id":"c","object":"chat.completion.chunk","model":"fake-1","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":50500,"completion_tokens":1,"total_tokens":50501,"prompt_tokens_details":{"cached_tokens":50000}}}`+"\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer up.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	abs, _ := filepath.Abs("../plugin/testdata/fake/index.js")
	if _, err := plugin.Add(ctx, abs); err != nil {
		t.Fatal(err)
	}
	if _, err := plugin.Providers(ctx); err != nil {
		t.Fatal(err)
	}
	for _, team := range []string{"a", "b", "c"} {
		st, err := provider.StartPluginSignIn("opendesign", 1, map[string]string{"where": "work", "team": team})
		if err != nil {
			t.Fatal(err)
		}
		if err := provider.SubmitSignInCallback(st.ID, "good"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := plugin.Providers(ctx); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetRouting("opendesign", provider.Weighted); err != nil {
		t.Fatal(err)
	}

	s := New()
	ask := func(t *testing.T, body string) string {
		t.Helper()
		mu.Lock()
		tried = nil
		mu.Unlock()
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(body)))
		mu.Lock()
		defer mu.Unlock()
		if rec.Code != 200 || len(tried) != 1 {
			t.Fatalf("%d %s (tried %v)", rec.Code, rec.Body.String(), tried)
		}
		return tried[0]
	}
	// turn is conversation conv's turn n, the user's message last, or
	// tools tool rounds into it, each reading another file (the same call
	// again and again is a tool loop magpie answers itself)
	turn := func(conv string, n, tools int) string {
		msgs := []string{`{"role":"system","content":"You are an agent."}`}
		for i := range n {
			if i > 0 {
				msgs = append(msgs, `{"role":"assistant","content":"ok"}`)
			}
			msgs = append(msgs, fmt.Sprintf(`{"role":"user","content":"%s, turn %d"}`, conv, i))
		}
		for i := range tools {
			id := fmt.Sprintf("t%d", i)
			msgs = append(msgs, `{"role":"assistant","content":null,"tool_calls":[{"id":"`+id+`","type":"function","function":{"name":"read","arguments":"{\"path\":\"`+id+`.go\"}"}}]}`, `{"role":"tool","tool_call_id":"`+id+`","content":"file `+id+`"}`)
		}
		return `{"model":"opendesign/fake-1","stream":true,"messages":[` + strings.Join(msgs, ",") + `]}`
	}
	count := func(seen []string) (map[string]int, int) {
		n, moves := map[string]int{}, 0
		for i, w := range seen {
			n[w]++
			if i > 0 && w != seen[i-1] {
				moves++
			}
		}
		return n, moves
	}

	t.Run("one conversation", func(t *testing.T) {
		routes.Forget("opendesign")
		var seen []string
		for n := range 120 {
			seen = append(seen, ask(t, turn("one conversation", n+1, 0)))
		}
		n, moves := count(seen)
		t.Logf("120 turns: %v, moved %d times: %s", n, moves, strings.Join(seen, ""))
		for _, a := range []string{"a", "b", "c"} {
			if n[a] < 30 {
				t.Fatalf("120 turns of one conversation went %v (%s), want each account 30 or more", n, strings.Join(seen, ""))
			}
		}
		// a move costs the conversation's cache once: it moves past
		// weightSlack, not at every turn
		if moves > 120/weightSlack {
			t.Fatalf("moved %d times in 120 turns (%s), want %d at most", moves, strings.Join(seen, ""), 120/weightSlack)
		}
	})

	t.Run("within a turn it stays", func(t *testing.T) {
		routes.Forget("opendesign")
		first := ask(t, turn("agent", 1, 0))
		for i := range 60 {
			if got := ask(t, turn("agent", 1, i+1)); got != first {
				t.Fatalf("tool round %d went to %s, want %s, where the turn began", i+1, got, first)
			}
		}
		// 61 requests there: the next turn goes to the round's pick
		if got := ask(t, turn("agent", 2, 0)); got == first {
			t.Fatalf("turn 2 stayed on %s after 61 requests there, want the round's pick", got)
		}
	})

	t.Run("conversations keeping the share keep their caches", func(t *testing.T) {
		routes.Forget("opendesign")
		var seen []string
		on := map[int]string{}
		for n := range 15 {
			for c := range 6 {
				got := ask(t, turn(fmt.Sprintf("side by side %d", c), n+1, 0))
				if was, ok := on[c]; ok && was != got {
					t.Fatalf("conversation %d moved from %s to %s at turn %d, want it kept for its cache", c, was, got, n+1)
				}
				on[c] = got
				seen = append(seen, got)
			}
		}
		n, _ := count(seen)
		t.Logf("6 conversations, 15 turns: %v", n)
		if n["a"] != 30 || n["b"] != 30 || n["c"] != 30 {
			t.Fatalf("6 conversations went %v, want 30 each", n)
		}
	})
}
