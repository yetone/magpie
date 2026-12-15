package gui

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/usage"
)

// The Sessions page asks for its newest rows first and more as the reader
// goes on (choco9527 on Discord: ~12,000 gateway sessions took the page
// seconds to open). sessions/manage gives ?limit= rows from ?offset=,
// newest first, with the agent's total and whether there are more; the
// tab still counts every one, and with no limit every row comes as before.
// One request indexes the recording store once, not once a row.
func TestSessionsManagePages(t *testing.T) {
	sandboxHome(t)
	sessions.Reset()
	t.Cleanup(sessions.Reset)
	if err := sessions.SetGatewayRecording(true, false); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Add(-time.Hour)
	const n = 7
	for i := range n {
		id := fmt.Sprintf("ses_%d", i)
		// ses_0 newest; each recorded on a day of its own
		usage.Append(usage.Record{Time: now.Add(-time.Duration(i) * time.Minute), Agent: "opencode", Session: id, Provider: "fake", Model: "m", Input: 10, Output: 5, Status: 200})
		if err := sessions.SaveGatewayTurn(sessions.GatewayTurn{Agent: "opencode", Session: id, Time: now.Add(-time.Duration(i) * 24 * time.Hour),
			Input: []sessions.Part{{Role: "user", Kind: "text", Text: "question " + id}}}); err != nil {
			t.Fatal(err)
		}
	}
	mux := http.NewServeMux()
	sessionManageRoutes(mux, folderOnly{})
	type page struct {
		Agents []struct {
			Agent string `json:"agent"`
			Count int    `json:"count"`
		} `json:"agents"`
		Sessions []struct {
			ID    string `json:"id"`
			Title string `json:"title"`
			Size  int64  `json:"size"`
			Via   []any  `json:"via"`
		} `json:"sessions"`
		Total int  `json:"total"`
		More  bool `json:"more"`
	}
	get := func(q string) page {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/sessions/manage?agent=opencode"+q, nil))
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", q, w.Code, w.Body)
		}
		var p page
		if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	ids := func(p page) []string {
		var out []string
		for _, s := range p.Sessions {
			out = append(out, s.ID)
		}
		return out
	}
	walks := sessions.GatewayIndexReads()
	all := get("")
	if got := sessions.GatewayIndexReads() - walks; got != 1 {
		t.Fatalf("one request walked the recording store %d times, want once", got)
	}
	if len(all.Sessions) != n || all.Total != n || all.More {
		t.Fatalf("no limit: %d rows, total %d, more %v; want every row", len(all.Sessions), all.Total, all.More)
	}
	for i, s := range all.Sessions {
		want := fmt.Sprintf("ses_%d", i)
		if s.ID != want || s.Title != "question "+want || s.Size == 0 || len(s.Via) == 0 {
			t.Fatalf("row %d: %+v, want %s titled, sized and with its calls", i, s, want)
		}
	}
	first := get("&limit=3")
	if !slices.Equal(ids(first), []string{"ses_0", "ses_1", "ses_2"}) || first.Total != n || !first.More {
		t.Fatalf("first page: %v total %d more %v", ids(first), first.Total, first.More)
	}
	if len(first.Agents) != 1 || first.Agents[0].Count != n {
		t.Fatalf("the tab counts every session, not the page's: %+v", first.Agents)
	}
	for _, s := range first.Sessions {
		if s.Title == s.ID || s.Size == 0 || len(s.Via) == 0 {
			t.Fatalf("a paged row is made whole: %+v", s)
		}
	}
	next := get("&limit=3&offset=3")
	if !slices.Equal(ids(next), []string{"ses_3", "ses_4", "ses_5"}) || !next.More {
		t.Fatalf("second page: %v more %v", ids(next), next.More)
	}
	last := get("&limit=3&offset=6")
	if !slices.Equal(ids(last), []string{"ses_6"}) || last.More || last.Total != n {
		t.Fatalf("last page: %v more %v total %d", ids(last), last.More, last.Total)
	}
	if past := get("&limit=3&offset=40"); len(past.Sessions) != 0 || past.More {
		t.Fatalf("past the end: %v more %v", ids(past), past.More)
	}
	// a limit offset+limit wraps past MaxInt with is every row left, not a
	// panic: Wails serves the window's requests with no recover, so a
	// handler's panic ends the app
	if huge := get(fmt.Sprintf("&limit=%d&offset=1", math.MaxInt)); len(huge.Sessions) != n-1 || huge.More || huge.Total != n {
		t.Fatalf("the largest limit: %v more %v total %d", ids(huge), huge.More, huge.Total)
	}
}

// choco9527's cases on #6541: 1,001 sessions in pages of 500 come as 500,
// 500 and 1; sessions of one time across a page's boundary are neither
// given twice nor left out, on every ask, whatever order the store keeps
// them in (they are in order of time, then id); and the search of what was said
// finds a word only the last page's session has.
func TestSessionsManagePagesOfOneTime(t *testing.T) {
	sandboxHome(t)
	sessions.Reset()
	t.Cleanup(sessions.Reset)
	if err := sessions.SetGatewayRecording(true, false); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Add(-time.Hour).Truncate(time.Minute)
	const n = 1001
	for i := range n {
		id := fmt.Sprintf("ses_%04d", (i*7919)%n) // ids out of time order
		// ten sessions a minute: each page's boundary is inside a minute
		usage.Append(usage.Record{Time: now.Add(-time.Duration(i/10) * time.Minute), Agent: "opencode", Session: id, Provider: "fake", Model: "m", Input: 10, Output: 5, Status: 200})
		text := "question " + id
		if i == n-1 {
			text += " zanzibarquokka"
		}
		if err := sessions.SaveGatewayTurn(sessions.GatewayTurn{Agent: "opencode", Session: id, Time: now.Add(-time.Duration(i/10) * time.Minute),
			Input: []sessions.Part{{Role: "user", Kind: "text", Text: text}}}); err != nil {
			t.Fatal(err)
		}
	}
	mux := http.NewServeMux()
	sessionManageRoutes(mux, folderOnly{})
	get := func(path string, v any) {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
		if err := json.Unmarshal(w.Body.Bytes(), v); err != nil {
			t.Fatal(err)
		}
	}
	type page struct {
		Sessions []struct {
			ID   string    `json:"id"`
			Last time.Time `json:"last"`
		} `json:"sessions"`
		Total int  `json:"total"`
		More  bool `json:"more"`
	}
	var lastID string
	for round := range 3 {
		seen := map[string]bool{}
		var sizes []int
		var prev time.Time
		for offset := 0; ; offset += 500 {
			var p page
			get(fmt.Sprintf("/api/sessions/manage?agent=opencode&limit=500&offset=%d", offset), &p)
			sizes = append(sizes, len(p.Sessions))
			for _, s := range p.Sessions {
				if seen[s.ID] {
					t.Fatalf("round %d: %s given twice", round, s.ID)
				}
				seen[s.ID] = true
				// of one time, by id: where a page ends doesn't hang on the
				// order the store keeps them in
				if !prev.IsZero() && (s.Last.After(prev) || s.Last.Equal(prev) && s.ID < lastID) {
					t.Fatalf("round %d: %s out of order after %s", round, s.ID, lastID)
				}
				prev = s.Last
				lastID = s.ID
			}
			if p.Total != n {
				t.Fatalf("total %d", p.Total)
			}
			if !p.More {
				break
			}
		}
		if !slices.Equal(sizes, []int{500, 500, 1}) || len(seen) != n {
			t.Fatalf("round %d: pages of %v, %d sessions; want 500, 500, 1 and every one", round, sizes, len(seen))
		}
	}
	if want := fmt.Sprintf("ses_%04d", ((n-1)*7919)%n); lastID != want {
		t.Fatalf("last page's session %s, want the oldest, %s", lastID, want)
	}
	var found struct {
		Hits []struct {
			ID string `json:"id"`
		} `json:"hits"`
	}
	get("/api/sessions/search?agent=opencode&q=zanzibarquokka", &found)
	if len(found.Hits) != 1 || found.Hits[0].ID != lastID {
		t.Fatalf("the search of what was said: %+v, want only %s, on the last page", found.Hits, lastID)
	}
}
