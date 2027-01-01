package gui

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/testenv"
	"github.com/yetone/magpie/internal/usage"
)

// The player asks for one bounded year, independently of the Overview's
// current period. No entry, account, private label or tool name comes back.
func TestYearStory(t *testing.T) {
	sandboxHome(t)
	now := time.Date(2024, 3, 1, 1, 0, 0, 0, time.UTC)
	old := usage.Clock
	usage.Clock = func() time.Time { return now }
	t.Cleanup(func() { usage.Clock = old })
	at := now.Add(-2 * time.Hour)
	usage.Append(usage.Record{Time: at, Agent: "claude", Provider: "openai", Model: "gpt-5.5", Session: "never-session", Input: 5000, Output: 70, CacheRead: 120, CacheWrite: 20, Status: 200})
	usage.Append(usage.Record{Time: at, Agent: "codex", Host: "never-host", Requested: "never-tool", Error: "never-error", Kind: usage.KindMCP, Source: usage.SourceMCP})
	usage.Append(usage.Record{Time: now.Add(-time.Minute), Agent: "never-agent@example.com", Provider: "never-private", Model: "/Users/never-project", Input: 321, Status: 200})
	usage.Append(usage.Record{Time: at.AddDate(-1, 0, 0), Model: "old", Input: 2, Status: 200})
	mux := http.NewServeMux()
	usageRoutes(mux, folderOnly{})
	do := func(query string) string {
		t.Helper()
		r := httptest.NewRecorder()
		mux.ServeHTTP(r, httptest.NewRequest("GET", "/api/usage/recap?tz=UTC&"+query, nil))
		if r.Code != 200 {
			t.Fatalf("read %s: %d %s", query, r.Code, r.Body)
		}
		return r.Body.String()
	}
	var page struct {
		Year  int
		To    string
		Daily []struct {
			Calls, Input, Output, CacheRead, CacheWrite, Unpriced, MCP int
			Cost                                                       float64
		}
		Via struct{ Calls, Failed, Servers, Tools int }
	}
	body := do("year=2024&story=1")
	if err := json.Unmarshal([]byte(body), &page); err != nil {
		t.Fatal(err)
	}
	if page.Year != 2024 || page.To != "2024-03-01" || len(page.Daily) != 61 {
		t.Fatalf("expected a day for every date through March 1 of a leap year, got %d days through %s", len(page.Daily), page.To)
	}
	d := page.Daily[59]
	if d.Calls != 1 || d.Input != 5000 || d.Output != 70 || d.CacheRead != 120 || d.CacheWrite != 20 || d.MCP != 1 {
		t.Fatalf("February 29: %+v", d)
	}
	if page.Daily[60].Unpriced != 1 || page.Daily[60].Input != 321 {
		t.Errorf("the call without a price still used tokens: %+v", page.Daily[60])
	}
	if v := page.Via; v.Calls != 1 || v.Failed != 1 || v.Tools != 1 || v.Servers != 1 {
		t.Errorf("MCP totals: %+v", v)
	}
	if strings.Contains(body, "never-") {
		t.Error("the story returned private identifiers")
	}
	var sheet usage.Totals
	if err := json.Unmarshal([]byte(do("year=2024")), &sheet); err != nil {
		t.Fatal(err)
	}
	if sheet.Input != d.Input+321 || sheet.Calls != 2 || sheet.Cost != d.Cost || sheet.Unpriced != d.Unpriced+1 {
		t.Errorf("summary totals differ from the story: %+v", sheet)
	}
	body = do("year=2023&story=1")
	if err := json.Unmarshal([]byte(body), &page); err != nil || page.Year != 2023 || len(page.Daily) != 365 || page.Daily[59].Input != 2 {
		t.Errorf("previous year: year %d, %d days, error %v", page.Year, len(page.Daily), err)
	}
}

// Routing compares only the same final gateway calls that survived the
// calendar cut and the user's clears. One day in Shanghai spans two UTC
// dates. No group or member names belong in the result.
func TestYearStoryRouting(t *testing.T) {
	now := time.Date(2026, 1, 1, 17, 0, 0, 0, time.UTC)
	old := usage.Clock
	usage.Clock = func() time.Time { return now }
	t.Cleanup(func() { usage.Clock = old })
	savingsFixtureAt(t, now)
	at := time.Date(2025, 12, 31, 16, 0, 0, 0, time.UTC)
	r := usage.Record{Time: at, Requested: "group/mix:high[1m]", Provider: "cheap", Model: "m-cheap", CacheRead: 1_000_000, Input: 1_000_000, Status: 200}
	usage.Append(r)
	r.Rejected = true
	usage.Append(r)
	r.Rejected, r.Source = false, usage.SourceReported
	usage.Append(r)
	mux := http.NewServeMux()
	usageRoutes(mux, folderOnly{})
	read := func(query string) map[int]*storySaving {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/usage/recap?story=1&"+query, nil))
		var story usageStory
		if err := json.Unmarshal(w.Body.Bytes(), &story); err != nil || w.Code != http.StatusOK {
			t.Fatalf("yearly savings: %d %v", w.Code, err)
		}
		if strings.Contains(w.Body.String(), "group/mix") || strings.Contains(w.Body.String(), "dear/m-dear") {
			t.Fatal("private routing labels in the story")
		}
		return story.Routing
	}
	const here = "year=2026&tz=Asia%2FShanghai"
	s := read(here)
	check := func(d *storySaving, calls, unpriced int, cost, alone float64) {
		t.Helper()
		if d == nil || d.Calls != calls || d.Unpriced != unpriced || math.Abs(d.Cost-cost) > 1e-8 || math.Abs(d.Alone-alone) > 1e-8 {
			t.Fatalf("got %+v, want %d priced, %d skipped, %f vs %f", d, calls, unpriced, cost, alone)
		}
	}
	check(s[0], 1, 0, 1.1, 5.5)
	check(s[1], 2, 1, 1.95, 8.25)
	check(read("year=2026&tz=UTC")[0], 2, 1, 1.95, 8.25)
	check(read("year=2025&tz=UTC")[364], 1, 0, 1.1, 5.5)
	if err := settings.ClearUsage("cheap", "m-cheap", at.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if r := read(here); len(r) != 1 || r[0] != nil {
		t.Error("cleared calls contributed to the comparison")
	}
	cfg := settings.Load()
	cfg.NoSavings = true
	if err := settings.Save(cfg); err != nil {
		t.Fatal(err)
	}
	if read(here) != nil {
		t.Error("routing savings were turned off")
	}
}

// An unread ledger must offer a retry. It must not turn into a year of
// zeroes, or leave the retry empty after access has been restored.
func TestYearStoryUnread(t *testing.T) {
	sandboxHome(t)
	now := time.Date(2024, 6, 1, 12, 0, 0, 0, time.UTC)
	old := usage.Clock
	usage.Clock = func() time.Time { return now }
	t.Cleanup(func() { usage.Clock = old })
	usage.Append(usage.Record{Time: now, Agent: "codex", Provider: "openai", Model: "gpt-5.5", Input: 750, Status: 200})
	restore := testenv.DenyRead(t, usage.Path())
	mux := http.NewServeMux()
	usageRoutes(mux, folderOnly{})
	read := func() *httptest.ResponseRecorder {
		rw := httptest.NewRecorder()
		mux.ServeHTTP(rw, httptest.NewRequest("GET", "/api/usage/recap?year=2024&story=1&tz=UTC", nil))
		return rw
	}
	if got := read(); got.Code != http.StatusServiceUnavailable {
		t.Errorf("unread ledger: got HTTP %d", got.Code)
	}
	restore()
	got := read()
	var page usageStory
	if err := json.Unmarshal(got.Body.Bytes(), &page); err != nil || got.Code != http.StatusOK || page.Partial || len(page.Daily) != now.YearDay() || page.Daily[now.YearDay()-1].Input != 750 {
		t.Fatalf("ledger after retry: HTTP %d, partial %t, %d days, %v", got.Code, page.Partial, len(page.Daily), err)
	}
}

// A first read of a long history outlasts anybody's patience. The recap opens
// without the sessions and says so; the read goes on, one for every page that
// asks, and a later request has them.
func TestYearStoryOpensBeforeSlowSessions(t *testing.T) {
	sandboxHome(t)
	now := time.Date(2024, 6, 1, 12, 0, 0, 0, time.UTC)
	old, most, slow, real := usage.Clock, storyActivityMost, storySlow, storyActivity
	usage.Clock = func() time.Time { return now }
	t.Cleanup(func() { usage.Clock, storyActivityMost, storySlow, storyActivity = old, most, slow, real })
	usage.Append(usage.Record{Time: now, Agent: "codex", Provider: "openai", Model: "gpt-5.5", Input: 750, Status: 200})
	var said lockedText
	log.SetOutput(&said)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })

	let, reads, stopped := make(chan struct{}), atomic.Int32{}, atomic.Bool{}
	storyActivity = func(ctx context.Context, through time.Time) (sessions.YearActivity, error) {
		reads.Add(1)
		<-let
		if ctx.Err() != nil {
			stopped.Store(true)
		}
		a := sessions.NoActivity(through)
		a.Sessions, a.Messages[now.YearDay()-1] = 3, 40
		return a, ctx.Err()
	}
	mux := http.NewServeMux()
	usageRoutes(mux, folderOnly{})
	read := func(ctx context.Context) (int, usageStory) {
		ctx, end := context.WithCancel(ctx)
		defer end() // as a server ends a request it has answered
		rw := httptest.NewRecorder()
		mux.ServeHTTP(rw, httptest.NewRequest("GET", "/api/usage/recap?year=2024&story=1&tz=UTC", nil).WithContext(ctx))
		var page usageStory
		if rw.Body.Len() != 0 {
			if err := json.Unmarshal(rw.Body.Bytes(), &page); err != nil {
				t.Fatal(err)
			}
		}
		return rw.Code, page
	}
	days := now.YearDay()
	opens := func() {
		t.Helper()
		for range 2 {
			code, page := read(t.Context())
			if code != http.StatusOK || !page.ActivityPending || page.Partial || page.Daily[days-1].Input != 750 {
				t.Fatalf("while the sessions are read: HTTP %d, pending %t, partial %t, %d days", code, page.ActivityPending, page.Partial, len(page.Daily))
			}
			if a := page.Activity; a.Sessions != 0 || len(a.Messages) != days || len(a.Tool) != days || len(a.Skill) != days || len(a.SessionDays) != days || a.Categories == nil {
				t.Fatalf("the sessions not read yet: %+v", a)
			}
		}
	}
	// A slow recap says once which step it is at. The records are read before
	// the sessions, and on a busy computer they alone took longer than 10ms:
	// the line then named them. It gets longer until the sessions are what it
	// waits for.
	for slow := 10 * time.Millisecond; ; slow *= 4 {
		storyActivityMost, storySlow = 5*slow, slow
		opens()
		if strings.Contains(said.String(), fmt.Sprintf("year in review 2024: still reading the sessions after %s", slow)) {
			break
		}
		if slow > 2*time.Second {
			t.Errorf("the log says %q", said.String())
			break
		}
	}

	// Closing the page ends its wait and not the read.
	storyActivityMost = time.Hour
	ctx, cancel := context.WithCancel(t.Context())
	gone := make(chan int)
	go func() {
		rw := httptest.NewRecorder()
		mux.ServeHTTP(rw, httptest.NewRequest("GET", "/api/usage/recap?year=2024&story=1&tz=UTC", nil).WithContext(ctx))
		gone <- rw.Body.Len()
	}()
	cancel()
	if n := <-gone; n != 0 {
		t.Errorf("a closed page was answered with %d bytes", n)
	}
	close(let)
	code, page := read(t.Context())
	if code != http.StatusOK || page.ActivityPending || page.Activity.Sessions != 3 || page.Activity.Messages[days-1] != 40 {
		t.Errorf("once they are read: HTTP %d, pending %t, %d sessions", code, page.ActivityPending, page.Activity.Sessions)
	}
	if stopped.Load() {
		t.Error("the read of the sessions ended with the request that started it")
	}
	if n := reads.Load(); n > 2 { // the last request may come after the first read is through
		t.Errorf("%d reads of the sessions for all the requests", n)
	}
}

// A year read in time says nothing in the log and leaves nothing out.
func TestYearStoryInTimeSaysNothing(t *testing.T) {
	sandboxHome(t)
	var said lockedText
	log.SetOutput(&said)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	at, stop := storyWatch(2024)
	at("the sessions")
	if !stop() || said.String() != "" {
		t.Errorf("a recap that was quick left a timer or said %q", said.String())
	}
}

// lockedText is a log written by a timer while a test reads it.
type lockedText struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedText) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedText) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}
