package gateway

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
)

// GoldenLoaf12h on X: an agy-cli account often stood "unavailable" on
// "agy bridge: agy never loaded the request's 15 tools: the bridge's MCP
// server, which agy starts through this plugin's own `nc` shim (not a
// netcat installed on this computer), didn't answer within 20s. …". The
// server and its shim are agy-cli's own, on this computer: the account was
// never asked anything, and a plain plugin 502 rested it on the backoff
// ladder. None is set aside for these words now.
const agyToolsUnloadedSaid = "agy bridge: agy never loaded the request's 15 tools: the bridge's MCP server, which agy starts through this plugin's own `nc` shim (not a netcat installed on this computer), didn't answer within 20s. The model would have seen none of them (nc shim: ok; its runtime: ok; MCP server: ok; control port 51234: listening; agy stderr: (empty))"

func TestAgyToolsUnloadedRestsNobody(t *testing.T) {
	for _, c := range []struct {
		status int
		said   string
	}{
		{http.StatusBadGateway, agyToolsUnloadedSaid},
		{http.StatusBadGateway, "agy bridge: agy never loaded the request's 1 tool: agy gave up on the bridge's MCP server, which it starts through this plugin's own `nc` shim (not a netcat installed on this computer), before it answered (\"Failed to preload the ide-tools MCP server\" in agy's log). The model would have seen none of them"},
		{http.StatusNotImplemented, "agy bridge: agy can't load the request's 4 tools: no folder agy can run its `nc` shim from"},
	} {
		t.Run(c.said[:60], func(t *testing.T) {
			fresh(t)
			acct := candidate{p: provider.PluginForTest("agy-cli", "agy-cli"), model: "gemini-3.5-flash", rest: "agy-cli"}
			body := []byte(`{"type":"error","error":{"type":"api_error","message":` + jsonStr(c.said) + `}}`)
			r := (&Server{}).restAfter(&acct, c.status, http.Header{}, body)
			if r.By != "off" {
				t.Fatalf("rest: %+v, want none", r)
			}
			if r, ok := restingOf(acct); ok {
				t.Fatalf("the account rests for agy-cli's own tool bridge: %+v", r)
			}
		})
	}
	// a key, a relay passing the words on, rests as before: its computer is
	// the one to mend
	fresh(t)
	key := candidate{p: provider.Provider{ID: "relay"}, model: "gemini-3.5-flash", rest: "relay"}
	body := []byte(`{"type":"error","error":{"type":"api_error","message":` + jsonStr(agyToolsUnloadedSaid) + `}}`)
	if r := (&Server{}).restAfter(&key, http.StatusBadGateway, http.Header{}, body); r.By == "off" {
		t.Fatalf("a key's 502 rested nobody: %+v", r)
	}
}

// The same through the gateway and the plugin host, with two agy-cli
// accounts: the 首选账号's agy never loads the tools once, the request goes
// on to the second account, and the next request asks the 首选账号 again.
func TestAgyToolsUnloadedThroughThePluginKeepsTheAccount(t *testing.T) {
	var mu sync.Mutex
	var asked []string
	failed := false
	t.Setenv("FAKE_NO_FREE", "1")
	pid := besideFake(t, "agy-cli", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.ReadAll(r.Body)
		who := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		mu.Lock()
		asked = append(asked, who)
		fail := who == "k1" && !failed
		if fail {
			failed = true
		}
		mu.Unlock()
		if fail {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadGateway)
			io.WriteString(w, `{"type":"error","error":{"type":"api_error","message":`+jsonStr(agyToolsUnloadedSaid)+`}}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, sse(`data: {"choices":[{"delta":{"content":"from `+who+`"}}]}`,
			`data: {"choices":[{"delta":{},"finish_reason":"stop"}]}`, `data: [DONE]`))
	}))
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if _, err := plugin.APIKey(ctx, "agy-cli", 0, nil, "k2", plugin.NewAccount); err != nil {
		t.Fatal(err)
	}
	plugin.WaitListed(ctx)
	if ls := provider.Logins(pid); len(ls) != 2 || !ls[0].Active || !ls[1].On {
		t.Fatalf("accounts %+v, want the first in use and a second on beside it", ls)
	}
	s := New()
	reset := func() string {
		mu.Lock()
		defer mu.Unlock()
		was := strings.Join(asked, ",")
		asked = nil
		return was
	}
	code, body := postAs(t, s, "", `{"model":"`+pid+`/fake-1","messages":[{"role":"user","content":"hi"}]}`)
	if got := reset(); code != 200 || !strings.Contains(body, "from k2") || got != "k1,k2" {
		t.Fatalf("with the 首选账号's tools unloaded: %d %s, asked %s; want k1 then k2", code, body, got)
	}
	if r := lastRoute(s); len(r.Tries) == 0 || r.Tries[0].Rest == nil || r.Tries[0].Rest.By != "off" {
		t.Fatalf("the first try: %+v, want no rest", r.Tries)
	}
	code, body = postAs(t, s, "", `{"model":"`+pid+`/fake-1","messages":[{"role":"user","content":"again"}]}`)
	if got := reset(); code != 200 || !strings.Contains(body, "from k1") || got != "k1" {
		t.Fatalf("the next request: %d %s, asked %s; want the 首选账号, not resting", code, body, got)
	}
}
