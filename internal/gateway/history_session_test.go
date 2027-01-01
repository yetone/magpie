package gateway

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// writeDay writes a day's file of the history as the gateway does, gzipped
// when it is over.
func writeDay(t *testing.T, day time.Time, over bool, routes ...Route) string {
	t.Helper()
	if err := os.MkdirAll(HistoryDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, r := range routes {
		line, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		b.Write(line)
		b.WriteByte('\n')
	}
	path := filepath.Join(HistoryDir(), day.Format(dayForm)+".jsonl")
	if err := os.WriteFile(path, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	if over {
		gzipFile(path)
		return path + ".gz"
	}
	return path
}

func routeIDs(rs []Route) (ids []int64) {
	for _, r := range rs {
		ids = append(ids, r.ID)
	}
	return ids
}

// A session's trace has its requests of every day kept and of the live
// trace, each once, in the order they ran, and no other session's.
func TestSessionRoutesGathersEveryDay(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	at := func(d, sec int) time.Time { return now.AddDate(0, 0, d).Add(time.Duration(sec) * time.Second) }
	r := func(id int64, when time.Time, agent, session string) Route {
		return Route{ID: id, Time: when, Agent: agent, Session: session, Model: "group/autopilot", Done: true, Status: 200}
	}
	helper := r(12, at(-3, 2), "codex", "other")
	helper.ParentSession = "s-1"
	writeDay(t, at(-3, 0), true,
		r(11, at(-3, 1), "codex", "s-1"), helper, r(13, at(-3, 3), "codex", "s-12"), r(14, at(-3, 4), "pi", "s-1"))
	// a day written as each request ended, not as it began
	writeDay(t, now, false, r(22, at(0, 9), "codex", "s-1"), r(21, at(0, 5), "codex", "s-1"))
	running := r(23, at(0, 12), "codex", "s-1")
	running.Done, running.Status = false, 0
	live := []Route{r(22, at(0, 9), "codex", "s-1"), running, r(24, at(0, 13), "codex", "s-2")}

	codex := func(a string) bool { return a == "codex" }
	got, cut := SessionRoutes(SessionAsk{Session: "s-1", Agent: codex}, live, 0)
	if want := []int64{11, 12, 21, 22, 23}; cut || !slices.Equal(routeIDs(got), want) {
		t.Fatalf("got %v, cut %v, want %v", routeIDs(got), cut, want)
	}
	if got[4].Done {
		t.Fatal("the running one says it is done")
	}
	// its latest, and said to be cut
	got, cut = SessionRoutes(SessionAsk{Session: "s-1", Agent: codex}, live, 2)
	if want := []int64{22, 23}; !cut || !slices.Equal(routeIDs(got), want) {
		t.Fatalf("got %v, cut %v, want %v", routeIDs(got), cut, want)
	}
	// any agent's
	if got, _ = SessionRoutes(SessionAsk{Session: "s-1"}, nil, 0); !slices.Contains(routeIDs(got), 14) {
		t.Fatalf("no agent asked for, and pi's is missing: %v", routeIDs(got))
	}
	if got, cut = SessionRoutes(SessionAsk{}, live, 0); len(got) != 0 || cut {
		t.Fatalf("nothing asked for gave %v", routeIDs(got))
	}
}

// An agent that sends no session id is gathered by its conversation, and a
// request that names a session is never taken for one without.
func TestSessionRoutesByConversation(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	writeDay(t, now, false,
		Route{ID: 1, Time: now, Agent: "pi", Conv: "c-1", Done: true},
		Route{ID: 2, Time: now.Add(time.Second), Agent: "pi", Conv: "c-1", Session: "s-9", Done: true},
		Route{ID: 3, Time: now.Add(2 * time.Second), Agent: "pi", Conv: "c-2", Done: true},
		// the id in what was asked, not as the conversation
		Route{ID: 4, Time: now.Add(3 * time.Second), Agent: "pi", Conv: "c-3", Error: `"c-1"`, Done: true})
	got, _ := SessionRoutes(SessionAsk{Convs: []string{"c-0", "c-1"}}, nil, 0)
	if want := []int64{1}; !slices.Equal(routeIDs(got), want) {
		t.Fatalf("got %v, want %v", routeIDs(got), want)
	}
}

// A day that can't be read whole leaves the trace said to be cut, never
// passed off as all there was.
func TestSessionRoutesSaysADayIsBroken(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	gz := writeDay(t, now.AddDate(0, 0, -1), true, Route{ID: 1, Time: now.AddDate(0, 0, -1), Session: "s-1", Done: true})
	b, err := os.ReadFile(gz)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(gz, b[:len(b)-9], 0o600); err != nil {
		t.Fatal(err)
	}
	writeDay(t, now, false, Route{ID: 2, Time: now, Session: "s-1", Done: true})
	got, cut := SessionRoutes(SessionAsk{Session: "s-1"}, nil, 0)
	if !cut || !slices.Contains(routeIDs(got), 2) {
		t.Fatalf("got %v, cut %v", routeIDs(got), cut)
	}
}

// A pool of hundreds of models lists every one in each request's order: a
// session of thousands of requests would be hundreds of megabytes. Only the
// seats tried go, with nothing of the prompt but its size.
func TestSessionRouteLeavesThePoolOut(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	full := Route{
		ID: 1, Time: now, Agent: "codex", Session: "s-1", Model: "group/autopilot", Done: true, Status: 200, Millis: 4200, TTFT: 900,
		Group:   &GroupRef{ID: "autopilot", Ref: "group/autopilot", Name: "Autopilot", Routing: "dynamic"},
		Dynamic: &DynamicDecision{Goal: "balanced", Phase: "main", Difficulty: 2.4, PickedTier: "frontier", PickedModel: "a/m-7"},
		Prompt:  &Prompt{Tokens: 1200, Turns: 2, Parts: []PromptPart{{Kind: PartChat, Tokens: 1200, Items: []PromptItem{{Name: "a private file"}}}}},
		Tries: []Try{
			{ID: "a:key", Model: "m-7", Status: 429, Fail: "quota", Done: true, Error: strings.Repeat("é", 1000)},
			{ID: "b:key", Model: "m-9", Status: 200, Done: true, TTFT: 900},
		},
	}
	for i := range 374 {
		full.Group.Members = append(full.Group.Members, "a/m")
		for _, p := range []string{"a", "b"} {
			full.Order = append(full.Order, Weighed{ID: p + ":key", Provider: p, Name: p, Model: "m-" + string(rune('0'+i%10)) + strings.Repeat("x", i/10), Pace: 3})
		}
		full.Dynamic.Top = append(full.Dynamic.Top, DynamicCandidate{Model: "a/m", Tier: "fast"})
	}
	writeDay(t, now, false, full)
	got, _ := SessionRoutes(SessionAsk{Session: "s-1"}, nil, 0)
	if len(got) != 1 {
		t.Fatalf("got %v", routeIDs(got))
	}
	r := got[0]
	seats := []string{}
	for _, w := range r.Order {
		seats = append(seats, w.ID+" "+w.Model)
	}
	if want := []string{"a:key m-0", "a:key m-7", "b:key m-9"}; !slices.Equal(seats, want) {
		t.Fatalf("seats %v, want %v", seats, want)
	}
	if r.Millis != 4200 || r.TTFT != 900 || r.Dynamic == nil || r.Dynamic.PickedModel != "a/m-7" || r.Prompt.Turns != 2 || r.Group.Name != "Autopilot" {
		t.Fatalf("lost what the trace draws: %+v", r)
	}
	if len(r.Dynamic.Top) != 3 {
		t.Fatalf("%d candidates, want the 3 the turn's pick is told by", len(r.Dynamic.Top))
	}
	full.Dynamic.Phase = "within_turn"
	if d := sessionRoute(full).Dynamic; d.Top != nil || len(full.Dynamic.Top) != 374 {
		t.Fatalf("a request within the turn brings %d candidates, its own route keeps %d", len(d.Top), len(full.Dynamic.Top))
	}
	if n := len([]rune(r.Tries[0].Error)); n != sessionErrMax+1 {
		t.Fatalf("the error is %d characters", n)
	}
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	if len(b) > 4<<10 || strings.Contains(string(b), "a private file") {
		t.Fatalf("%d bytes: %s", len(b), b)
	}
}

// Drawing a session's trace doesn't wait for a day being written out, nor
// hold a request that is about to be.
func TestSessionRoutesTakesNoLock(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	now := time.Now()
	writeDay(t, now, false, Route{ID: 7, Time: now, Agent: "codex", Session: "s", Done: true})
	history.mu.Lock()
	defer history.mu.Unlock()
	done := make(chan []Route, 1)
	go func() { rs, _ := SessionRoutes(SessionAsk{Session: "s"}, nil, SessionMax); done <- rs }()
	select {
	case rs := <-done:
		if len(rs) != 1 || rs[0].ID != 7 {
			t.Fatalf("%+v", rs)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the read waited for the history's lock")
	}
}
