package gui

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/sessions"
)

// keepRoutes writes routes to the history as t's day has them.
func keepRoutes(t *testing.T, day time.Time, routes ...gateway.Route) {
	t.Helper()
	if err := os.MkdirAll(gateway.HistoryDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	for _, r := range routes {
		j, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		b.Write(append(j, '\n'))
	}
	if err := os.WriteFile(filepath.Join(gateway.HistoryDir(), day.Format("2006-01-02")+".jsonl"), b.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}

// sessionTrace asks for a session as the Routing page does.
func sessionTrace(t *testing.T, mux *http.ServeMux, query string) []int64 {
	t.Helper()
	var got struct {
		Routes []routeJSON `json:"routes"`
		Cut    bool        `json:"cut"`
	}
	getJSON(t, mux, "/api/gateway/session-trace?"+query, &got)
	if got.Cut {
		t.Fatalf("%s: said to be cut", query)
	}
	ids := []int64{}
	for _, r := range got.Routes {
		ids = append(ids, r.ID)
	}
	return ids
}

// The Routing page's model trace asks for a whole session: its requests
// from every day kept, a helper's among them, no other session's nor
// another agent's of the same id, and none asked for is an error.
func TestSessionTraceIsOneSession(t *testing.T) {
	sandboxHome(t)
	mux := keptMux(t)
	traceRoutes(mux)
	now := time.Now()
	yesterday := now.AddDate(0, 0, -1)
	keepRoutes(t, yesterday, gateway.Route{ID: 1, Time: yesterday, Agent: "codex", Session: "s-1", Done: true})
	keepRoutes(t, now,
		gateway.Route{ID: 2, Time: now, Agent: "codex", Session: "helper", ParentSession: "s-1", Done: true},
		gateway.Route{ID: 3, Time: now, Agent: "codex", Session: "s-2", Done: true},
		gateway.Route{ID: 4, Time: now, Agent: "pi", Session: "s-1", Done: true},
		// the words that opened s-1, sent by nobody's session
		gateway.Route{ID: 5, Time: now, Agent: "codex", Conv: "c-1", Done: true},
	)
	if got, want := sessionTrace(t, mux, "agent=codex&session=s-1&conv=c-1"), []int64{1, 2}; !slices.Equal(got, want) {
		t.Errorf("s-1's requests are %v, want %v", got, want)
	}
	if got, want := sessionTrace(t, mux, "agent=codex&conv=c-1"), []int64{5}; !slices.Equal(got, want) {
		t.Errorf("c-1's requests are %v, want %v", got, want)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/gateway/session-trace?agent=codex", nil))
	if rec.Code != http.StatusBadRequest {
		t.Errorf("no session named: %d %s", rec.Code, rec.Body)
	}
}

// dsh and Dim send no session id: the page names their requests by the
// session files, and the history keeps them without. A session is found by
// the conversations its file lists, and a fork's requests, which open as
// its source's do, aren't the source's.
func TestSessionTraceOfAnAgentThatNamesNoSession(t *testing.T) {
	sandboxHome(t)
	mux := keptMux(t)
	traceRoutes(mux)
	list := []sessions.Session{
		{Agent: "dsh", ID: "source", Convs: []string{"open", "after"}, ResponseIDs: []string{"r-1", "r-2"}},
		{Agent: "dsh", ID: "fork", ForkOf: "source", ResponseIDs: []string{"r-3"}},
	}
	routeConvs.Lock()
	routeConvs.of, routeConvs.at = routeOwners(list), time.Now()
	routeConvs.Unlock()
	t.Cleanup(func() {
		routeConvs.Lock()
		routeConvs.of, routeConvs.at = nil, time.Time{}
		routeConvs.Unlock()
	})
	defer func(f, k time.Duration) { convsFresh, convsKept = f, k }(convsFresh, convsKept)
	convsFresh, convsKept = time.Hour, time.Hour
	now := time.Now()
	keepRoutes(t, now,
		gateway.Route{ID: 1, Time: now, Agent: "dsh", Conv: "open", ResponseID: "r-1", Done: true},
		gateway.Route{ID: 2, Time: now, Agent: "dsh", Conv: "after", ResponseID: "r-2", Done: true},
		gateway.Route{ID: 3, Time: now, Agent: "dsh", Conv: "open", ResponseID: "r-3", Done: true},
		gateway.Route{ID: 4, Time: now, Agent: "dsh", Conv: "another", ResponseID: "r-4", Done: true},
	)
	if got, want := sessionTrace(t, mux, "agent=dsh&session=source&conv=open"), []int64{1, 2}; !slices.Equal(got, want) {
		t.Errorf("the source's requests are %v, want %v", got, want)
	}
	if got, want := sessionTrace(t, mux, "agent=dsh&session=fork&conv=open"), []int64{3}; !slices.Equal(got, want) {
		t.Errorf("the fork's requests are %v, want %v", got, want)
	}
}
