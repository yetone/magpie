package library

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/gateway"
)

// JiasongShao on X: a server in the Library at this magpie's own router,
// http://127.0.0.1:3425/mcp/magpie/hub/agy, ticked for agy behind the
// router, had the router list itself, and that list list itself again,
// without end: threads and memory grew until magpie was stopped. The
// router asked by itself gives nothing, so agy's list is the other
// servers' tools at once, the router is asked a handful of times, not
// without end, and a call of the server's name says why. The address for
// other apps (/mcp/magpie/hub) the same.
func TestHubThatReachesItselfEnds(t *testing.T) {
	for _, c := range []struct{ name, path, agent string }{
		{"agent", "/mcp/magpie/hub/agy", "agy"},
		{"other apps", "/mcp/magpie/hub", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			hubSandbox(t)
			var seen http.Header
			up := httptest.NewServer(mcpHandler(t, false, &seen))
			t.Cleanup(up.Close)
			var asked atomic.Int64
			h := gateway.New().Handler()
			gw := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.HasPrefix(r.URL.Path, gateway.HubMCPAll) {
					asked.Add(1)
				}
				h.ServeHTTP(w, r)
			}))
			// a loop left running is cut, not waited for
			t.Cleanup(func() { hubStopAll(); gw.CloseClientConnections(); gw.Close() })
			ok(t)(SaveServer("", Server{Name: "up", Transport: "http", URL: up.URL, Agents: []string{"agy"}}))
			ok(t)(SaveServer("", Server{Name: "self", Transport: "http", URL: gw.URL + c.path, Agents: []string{"agy"}}))
			ok(t)(SetMCPHub(true))

			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			start := time.Now()
			evs := postMCP(ctx, t, gw.URL+c.path, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/list"})
			if len(evs) != 1 {
				t.Fatalf("tools/list: %v after %v, %d router requests", show(evs), time.Since(start), asked.Load())
			}
			var r struct {
				Tools []struct{ Name string } `json:"tools"`
			}
			if err := json.Unmarshal(evs[0]["result"], &r); err != nil {
				t.Fatalf("tools/list: %s", evs[0]["result"])
			}
			var names []string
			for _, x := range r.Tools {
				names = append(names, x.Name)
			}
			if !strings.Contains(strings.Join(names, " "), "up__a") || strings.Contains(strings.Join(names, " "), "self__") {
				t.Errorf("tools %v, want up's and none of the router's own through itself", names)
			}
			if d := time.Since(start); d > 5*time.Second {
				t.Errorf("tools/list took %v", d)
			}
			// nothing goes on asking once the list is in: a handful of
			// asks (initialize, lists, its event stream), not thousands
			n := asked.Load()
			time.Sleep(2 * time.Second)
			if m := asked.Load(); m > 20 {
				t.Errorf("the router was asked %d times, then %d two seconds later: it asks itself", n, m)
			}
			// a call of the server by name is told why it gives nothing
			res, err := theHub{}.Call(ctx, c.agent, "self", "up__a", json.RawMessage(`{}`))
			if err == nil {
				if !strings.Contains(string(res), "itself") {
					t.Errorf("self's up__a ran through the router itself: %s", res)
				}
			} else if !strings.Contains(err.Error(), "itself") {
				t.Errorf("self's up__a: %v, want it said the router reached itself", err)
			}
		})
	}
}

// postMCP posts body to the router at u, taking JSON back.
func postMCP(ctx context.Context, t *testing.T, u string, body any) []map[string]json.RawMessage {
	t.Helper()
	b, _ := json.Marshal(body)
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", jsonAccept)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Errorf("post: %v", err)
		return nil
	}
	defer resp.Body.Close()
	var m map[string]json.RawMessage
	if err := json.NewDecoder(resp.Body).Decode(&m); err != nil {
		t.Errorf("%d reply: %v", resp.StatusCode, err)
		return nil
	}
	return []map[string]json.RawMessage{m}
}

// A server that reaches the router again without saying which routers it
// came through (an older magpie's router between, which says only "1") is
// asked for one list at a time: the list it
// asks for while its own is being asked for waits for that one, and ends
// with it, instead of asking again and again without end.
func TestHubLoopThroughAnotherEnds(t *testing.T) {
	hubSandbox(t)
	var seen http.Header
	up := httptest.NewServer(mcpHandler(t, false, &seen))
	t.Cleanup(up.Close)
	var asked atomic.Int64
	h := gateway.New().Handler()
	gw := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, gateway.HubMCPAll) {
			asked.Add(1)
		}
		h.ServeHTTP(w, r)
	}))
	// between: passes each request on to the router as an older magpie's
	// router does, saying only that a router asks ("1"), not which
	to, _ := url.Parse(gw.URL)
	pass := httputil.NewSingleHostReverseProxy(to)
	pass.FlushInterval = -1
	between := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Header.Set(gateway.RouterHeader, "1")
		// on this computer, as the router's own asks are
		r.Header["X-Forwarded-For"] = nil
		pass.ServeHTTP(w, r)
	}))
	t.Cleanup(func() {
		hubStopAll()
		between.CloseClientConnections()
		gw.CloseClientConnections()
		between.Close()
		gw.Close()
	})
	ok(t)(SaveServer("", Server{Name: "up", Transport: "http", URL: up.URL, Agents: []string{"agy"}}))
	ok(t)(SaveServer("", Server{Name: "round", Transport: "http", URL: between.URL + "/mcp/magpie/hub/agy", Agents: []string{"agy"}}))
	ok(t)(SetMCPHub(true))

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	start := time.Now()
	got := hubNames(theHub{}.Tools(ctx, "agy"))
	t.Logf("listed in %v, the router asked %d times", time.Since(start), asked.Load())
	if !slices.Contains(got, "up/a") {
		t.Errorf("agy's tools %v, want up's", got)
	}
	// the first connect waits for initialize, which waits for the
	// router's own servers, this one among them (hubDescribeWait), as
	// before: the list after it doesn't wait again
	if d := time.Since(start); d > 8*time.Second {
		t.Errorf("listed in %v", d)
	}
	n := asked.Load()
	time.Sleep(2 * time.Second)
	if m := asked.Load(); m > 20 {
		t.Errorf("the router was asked %d times, then %d two seconds later: it asks itself round", n, m)
	}
}

// A session at another magpie's router, dialed once for every agent, says
// on each request which routers that request's call came through, this
// one last, not those of the dial: a router two hops on sees itself.
func TestRouterSessionSaysEachCallsRouters(t *testing.T) {
	hubSandbox(t)
	var seen http.Header
	up := httptest.NewServer(mcpHandler(t, false, &seen))
	t.Cleanup(up.Close)
	ctx := context.Background()
	c, err := dialHTTP(ctx, &Server{Name: "there", Transport: "http", URL: up.URL + gateway.HubMCPAll + "/agy"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.close)
	self := gateway.RouterVia(ctx)
	if _, err := c.ask(ctx, "tools/list", nil); err != nil || seen.Get(gateway.RouterHeader) != self {
		t.Errorf("an agent's list said %q (%v), want %q", seen.Get(gateway.RouterHeader), err, self)
	}
	if _, err := c.ask(gateway.WithRouter(ctx, "a"), "tools/list", nil); err != nil || seen.Get(gateway.RouterHeader) != "a,"+self {
		t.Errorf("a list for router a said %q (%v), want %q", seen.Get(gateway.RouterHeader), err, "a,"+self)
	}
}
