package gui

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/sessions"
)

// The tests that name a route by a listing they made wait for the whole
// listing, as the page did before it stopped waiting for it.
func init() { convsWait = time.Minute }

// yyhhyyyyyy on X: from 0.1.5263 the Routing page stayed on its first
// frame, nothing drawn. A Dim request names no session, so the trace
// listed every agent's sessions to name it, in the page's request: over a
// large history, or after an upgrade that reads every session again, that
// took seconds to minutes. The trace answers while the listing is under
// way, its Dim route unnamed, and once the listing is in, a page that
// sends back the listing it had is sent the route again, named.
func TestRoutingTraceNeverWaitsForTheListing(t *testing.T) {
	sandboxHome(t)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"ok"}}]}`)
	}))
	defer up.Close()
	if err := provider.Save(provider.Provider{ID: "routed", Name: "Routed", Chat: up.URL, Key: "fixture"}); err != nil {
		t.Fatal(err)
	}
	s := gateway.New()
	was := served.Load()
	served.Store(s)
	t.Cleanup(func() { served.Store(was) })

	// Dim's own request (captured), so the gateway keys it by its first prompt
	raw, err := os.ReadFile(filepath.Join("..", "gateway", "testdata", "dim_chat.json"))
	if err != nil {
		t.Fatal(err)
	}
	var captured struct {
		UserAgent string         `json:"user_agent"`
		Body      map[string]any `json:"body"`
	}
	if err := json.Unmarshal(raw, &captured); err != nil {
		t.Fatal(err)
	}
	captured.Body["model"] = "routed/m"
	delete(captured.Body, "stream")
	body, _ := json.Marshal(captured.Body)
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/v1/chat/completions", bytes.NewReader(body))
	r.Header.Set("User-Agent", captured.UserAgent)
	r.Header.Set("Content-Type", "application/json")
	s.Handler().ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("gateway: %d %.200s", w.Code, w.Body)
	}
	conv := sessions.DimConv("Please fix the flaky login test")
	if rs := s.Trace(t.Context(), 0, 0).Routes; len(rs) != 1 || rs[0].Agent != "dim" || rs[0].Conv != conv || rs[0].Session != "" {
		t.Fatalf("want one Dim route keyed by its first prompt, unnamed: %+v", rs)
	}

	// a listing held until the test lets it go
	release := make(chan []sessions.Session)
	listing := make(chan struct{}, 4)
	lister, wait := listForOwners, convsWait
	t.Cleanup(func() { listForOwners, convsWait = lister, wait })
	listForOwners = func() []sessions.Session {
		listing <- struct{}{}
		return <-release
	}
	convsWait = 50 * time.Millisecond
	reset := func() {
		routeConvs.Lock()
		routeConvs.of, routeConvs.at, routeConvs.gen, routeConvs.listed = nil, time.Time{}, 0, nil
		routeConvs.Unlock()
	}
	reset()
	t.Cleanup(reset)
	// a listing still held when the test ends is let go, and has ended
	// before what it writes is reset
	t.Cleanup(func() {
		close(release)
		if _, l := convsGen(); l != nil {
			<-l
		}
	})

	mux := http.NewServeMux()
	traceRoutes(mux)
	type answer struct {
		Seq    int64 `json:"seq"`
		Owners int   `json:"owners"`
		Routes []struct {
			ID      int64  `json:"id"`
			Session string `json:"session"`
		} `json:"routes"`
	}
	get := func(query string) answer {
		t.Helper()
		got := make(chan *httptest.ResponseRecorder, 1)
		go func() {
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/gateway/trace?"+query, nil))
			got <- w
		}()
		select {
		case w := <-got:
			var a answer
			if err := json.Unmarshal(w.Body.Bytes(), &a); err != nil || w.Code != http.StatusOK {
				t.Fatalf("trace?%s: %d %v %.200s", query, w.Code, err, w.Body)
			}
			return a
		case <-time.After(20 * time.Second):
			// the listing is held: a trace waiting for it waits for good
			t.Fatalf("trace?%s waited for the sessions' listing", query)
		}
		return answer{}
	}

	// the page's first trace: the listing starts, and the trace answers
	// without it, the route unnamed
	first := get("after=0")
	if len(first.Routes) != 1 || first.Routes[0].Session != "" {
		t.Fatalf("first trace: %+v", first)
	}
	<-listing
	// a poll while it is still under way doesn't wait for it either, and
	// starts no second listing
	if a := get("after=0&owners=" + strconv.Itoa(first.Owners)); len(a.Routes) != 1 || a.Routes[0].Session != "" {
		t.Fatalf("a trace while the listing is under way: %+v", a)
	}
	select {
	case <-listing:
		t.Fatal("a second listing began while one was under way")
	default:
	}

	// the page waits on; the listing comes in naming the route's session,
	// and the waiting trace sends the route again, named
	done := make(chan answer, 1)
	go func() {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/gateway/trace?wait=1&after="+strconv.FormatInt(first.Seq, 10)+"&owners="+strconv.Itoa(first.Owners), nil))
		var a answer
		json.Unmarshal(w.Body.Bytes(), &a)
		done <- a
	}()
	release <- []sessions.Session{{Agent: "dim", ID: "dim-session-1", Convs: []string{conv}}}
	var again answer
	select {
	case again = <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("the waiting trace never heard the listing was in")
	}
	if again.Owners == first.Owners {
		t.Fatalf("the listing that named the route is the one the page had: %d", again.Owners)
	}
	if len(again.Routes) != 1 || again.Routes[0].Session != "dim-session-1" {
		t.Fatalf("the route is not sent again named: %+v", again)
	}

	// a page that has it now waits as before, sent nothing again
	if a := get("after=" + strconv.FormatInt(again.Seq, 10) + "&owners=" + strconv.Itoa(again.Owners)); len(a.Routes) != 0 || a.Owners != again.Owners {
		t.Fatalf("the route sent again to a page that has it named: %+v", a)
	}
	// a page from before (no owners) is answered as it was
	if a := get("after=" + strconv.FormatInt(again.Seq, 10)); len(a.Routes) != 0 {
		t.Fatalf("a page with no owners sent the route again: %+v", a)
	}
}
