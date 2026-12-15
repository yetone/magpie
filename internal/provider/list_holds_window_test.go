package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// windowRelay serves an OpenAI-compatible /v1/models whose models each
// say the window it holds (context_length, as vLLM-based relays and
// OpenRouter tell it), or a 502 while down, and counts the times it was
// asked.
type windowRelay struct {
	window atomic.Int64
	down   atomic.Bool
	asked  atomic.Int32
	srv    *httptest.Server
}

func newWindowRelay(t *testing.T, window int) *windowRelay {
	r := &windowRelay{}
	r.window.Store(int64(window))
	r.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path != "/v1/models" {
			http.NotFound(w, req)
			return
		}
		r.asked.Add(1)
		if r.down.Load() {
			http.Error(w, "down", http.StatusBadGateway)
			return
		}
		var data []map[string]any
		for _, id := range []string{"strata-pro", "strata-air"} {
			data = append(data, map[string]any{"id": id, "object": "model", "owned_by": "strata", "context_length": r.window.Load()})
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"object": "list", "data": data})
	}))
	t.Cleanup(r.srv.Close)
	return r
}

// servedWindows is the window each model of provider id is served with.
func servedWindows(t *testing.T, id string) map[string]int {
	t.Helper()
	out := map[string]int{}
	for _, e := range Served() {
		if strings.HasPrefix(e.ID, id+"/") {
			out[e.ID] = e.Context
		}
	}
	if len(out) == 0 {
		t.Fatalf("%s serves nothing", id)
	}
	return out
}

func allWindows(got map[string]int, n int) bool {
	for _, c := range got {
		if c != n {
			return false
		}
	}
	return true
}

// fetchedThen waits until the clock reads past the time id's list was
// fetched, so an edit made next is stamped after it even where the clock
// moves in coarse steps (Windows).
func fetchedThen(t *testing.T, id string) time.Time {
	t.Helper()
	p, err := Find(id)
	if err != nil {
		t.Fatal(err)
	}
	at, ok := p.Fetched()
	if !ok {
		t.Fatalf("%s has no list", id)
	}
	for !time.Now().After(at) {
		runtime.Gosched()
	}
	return at
}

// forgetListsTried forgets when each list was last asked for, how many
// fetches failed in a row and which set picks aside, as a gateway started
// again would; the test's own times run ahead of the clock.
func forgetListsTried() {
	listsTried.Lock()
	clear(listsTried.m)
	listsTried.Unlock()
	listsFailed.Lock()
	clear(listsFailed.m)
	listsFailed.Unlock()
	listsAside.Lock()
	clear(listsAside.m)
	listsAside.Unlock()
}

// qzcn2 on X: a relay's list, fetched while its server said 262144, held
// the 393216 its user then set for all its models ("*") down to 262144,
// in every agent's window, once the server took 393216, until the list
// was fetched again by hand. A list that holds the window its user set is
// fetched again by the gateway at once when the window was set after it,
// and every 6 hours while it still holds it; a list that holds nothing is
// on the schedule every fetched list has (KeptListEvery), one the user set
// to "off" and a window set for the model itself make nothing due, and a
// fetch that fails keeps the last list.
func TestListHoldingTheUsersWindowIsFetchedAgain(t *testing.T) {
	autolistHome(t)
	t.Cleanup(forgetListsTried)
	r := newWindowRelay(t, 262144)
	if err := Save(Provider{ID: "strata", Name: "Strata", Chat: r.srv.URL + "/v1", Key: "sk-strata"}); err != nil {
		t.Fatal(err)
	}
	refetchRelay(t, "strata")
	if got := servedWindows(t, "strata"); !allWindows(got, 262144) {
		t.Fatalf("as listed: %v", got)
	}
	fetchedThen(t, "strata")
	r.window.Store(393216) // the server takes more now; the list says 262144
	p, err := Find("strata")
	if err != nil {
		t.Fatal(err)
	}
	if err := SetContext(*p, "*", 393216); err != nil {
		t.Fatal(err)
	}
	// held by the list as fetched, as #2112 has it
	if got := servedWindows(t, "strata"); !allWindows(got, 262144) {
		t.Fatalf("held: %v", got)
	}
	p, _ = Find("strata")
	if !p.ListHoldsWindow() || p.RefreshSchedule() != HeldListEvery {
		t.Fatalf("holds %v, schedule %q", p.ListHoldsWindow(), p.RefreshSchedule())
	}
	asked := r.asked.Load()
	now := time.Now()
	// set after the list was fetched: due at once, not in 6 hours
	if got := refreshDueLists(context.Background(), now); !slices.Equal(got, []string{"strata"}) || r.asked.Load() != asked+1 {
		t.Fatalf("asked %v (%d times)", got, r.asked.Load()-asked)
	}
	if got := servedWindows(t, "strata"); !allWindows(got, 393216) {
		t.Fatalf("after the fetch: %v", got)
	}
	// the window the user set is had: no schedule of its own any more,
	// the one every fetched list has (KeptListEvery), from this fetch
	p, _ = Find("strata")
	if p.ListHoldsWindow() || p.RefreshSchedule() != KeptListEvery {
		t.Fatalf("still holds %v, schedule %q", p.ListHoldsWindow(), p.RefreshSchedule())
	}
	if got := refreshDueLists(context.Background(), now.Add(5*time.Hour)); len(got) != 0 {
		t.Fatalf("a list that holds nothing was asked before its 6 hours: %v", got)
	}

	// the user sets more than the server takes: fetched once for the edit,
	// then every 6 hours while the server still says less
	fetchedThen(t, "strata")
	p, _ = Find("strata")
	if err := SetContext(*p, "*", 1048576); err != nil {
		t.Fatal(err)
	}
	forgetListsTried()
	asked = r.asked.Load()
	now = time.Now()
	if got := refreshDueLists(context.Background(), now); !slices.Equal(got, []string{"strata"}) {
		t.Fatalf("not asked after the edit: %v", got)
	}
	if got := servedWindows(t, "strata"); !allWindows(got, 393216) {
		t.Fatalf("held by the server's word: %v", got)
	}
	if got := refreshDueLists(context.Background(), now.Add(5*time.Hour)); len(got) != 0 {
		t.Fatalf("asked again before its 6 hours: %v", got)
	}
	r.window.Store(1048576)
	if got := refreshDueLists(context.Background(), now.Add(6*time.Hour+time.Minute)); !slices.Equal(got, []string{"strata"}) || r.asked.Load() != asked+2 {
		t.Fatalf("asked %v (%d times) after 6 hours", got, r.asked.Load()-asked)
	}
	if got := servedWindows(t, "strata"); !allWindows(got, 1048576) {
		t.Fatalf("after the scheduled fetch: %v", got)
	}

	// a fetch that fails keeps the last list, and the window it gives
	fetchedThen(t, "strata")
	p, _ = Find("strata")
	if err := SetContext(*p, "*", 2000000); err != nil {
		t.Fatal(err)
	}
	r.down.Store(true)
	forgetListsTried()
	now = time.Now()
	if got := refreshDueLists(context.Background(), now); !slices.Equal(got, []string{"strata"}) {
		t.Fatalf("not asked after the edit: %v", got)
	}
	if got := servedWindows(t, "strata"); len(got) != 2 || !allWindows(got, 1048576) {
		t.Fatalf("after a failed fetch: %v", got)
	}
	if got := refreshDueLists(context.Background(), now.Add(time.Minute)); len(got) != 0 {
		t.Fatalf("a list that failed a minute ago was asked again: %v", got)
	}

	// "off": asked only when told
	if err := SetRefreshEvery("strata", "off"); err != nil {
		t.Fatal(err)
	}
	r.down.Store(false)
	forgetListsTried()
	asked = r.asked.Load()
	if got := refreshDueLists(context.Background(), time.Now().Add(7*time.Hour)); len(got) != 0 || r.asked.Load() != asked {
		t.Fatalf("a list set to off was asked: %v", got)
	}
	if p, _ := Find("strata"); p.RefreshEvery != "off" {
		t.Fatalf("off kept as %q", p.RefreshEvery)
	}

	// a window set for each model is the user's own, never held
	p, _ = Find("strata")
	if _, err := DropContext(*p, "*"); err != nil {
		t.Fatal(err)
	}
	if err := SetRefreshEvery("strata", "off"); err != nil {
		t.Fatal(err)
	}
	for _, m := range []string{"strata-pro", "strata-air"} {
		p, _ = Find("strata")
		if err := SetContext(*p, m, 2000000); err != nil {
			t.Fatal(err)
		}
	}
	p, _ = Find("strata")
	if p.ListHoldsWindow() || p.RefreshInterval() != 0 {
		t.Fatalf("a window set per model holds %v, schedule %q", p.ListHoldsWindow(), p.RefreshSchedule())
	}
	if got := servedWindows(t, "strata"); !allWindows(got, 2000000) {
		t.Fatalf("set per model: %v", got)
	}
}
