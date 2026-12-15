package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync/atomic"
	"testing"
	"time"
)

// vendorList is a vendor's /v1/models that lists the ids it holds, fails,
// or lists nothing, as told, and counts the times it was asked.
type vendorList struct {
	ids   atomic.Value
	mode  atomic.Value // "list", "fail" or "empty"
	asked atomic.Int32
	srv   *httptest.Server
}

func newVendorList(t *testing.T, ids ...string) *vendorList {
	v := &vendorList{}
	v.ids.Store(ids)
	v.mode.Store("list")
	v.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path != "/v1/models" {
			http.NotFound(w, req)
			return
		}
		v.asked.Add(1)
		data := []map[string]any{}
		switch v.mode.Load().(string) {
		case "fail":
			http.Error(w, "upstream down", http.StatusBadGateway)
			return
		case "list":
			for _, id := range v.ids.Load().([]string) {
				data = append(data, map[string]any{"id": id, "object": "model", "owned_by": "deepseek"})
			}
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"object": "list", "data": data})
	}))
	t.Cleanup(v.srv.Close)
	return v
}

func (v *vendorList) set(ids ...string) {
	v.ids.Store(ids)
	v.mode.Store("list")
}

func fetchedAt(t *testing.T, id string) time.Time {
	t.Helper()
	p, err := Find(id)
	if err != nil {
		t.Fatal(err)
	}
	at, ok := p.Fetched()
	if !ok {
		t.Fatalf("%s has no list", id)
	}
	return at
}

// forgetAsked forgets when each list was last asked for only: the test's
// own times run ahead of the clock, and a retry's wait is not what each
// step is about.
func forgetAsked() {
	listsTried.Lock()
	clear(listsTried.m)
	listsTried.Unlock()
}

func sorted(s []string) []string {
	s = slices.Clone(s)
	slices.Sort(s)
	return s
}

// Masiluna on Discord: DeepSeek took "DeepSeek V4 Flash" off its list,
// and the provider of their key kept it ticked, offered to every agent and
// routing group and sent to DeepSeek, until they pressed Fetch models and
// unticked it by hand. A list fetched once is fetched again every
// KeptListEvery by the gateway, as Fetch models does: a pick the vendor
// took off is set aside and no longer served, a pick typed by hand stays,
// a read that fails or lists nothing changes no pick, and a pick that
// comes back is picked and served again. The list is asked again soon
// after it set a pick aside, and a stale editor's Save doesn't pick it
// again. "off" asks it only when told.
func TestKeptListSetsAsideAPickTheVendorTookOff(t *testing.T) {
	autolistHome(t)
	t.Cleanup(forgetListsTried)
	v := newVendorList(t, "deepseek-v4-flash", "deepseek-v4-pro")
	if err := Save(Provider{ID: "ds", Name: "DeepSeek", Chat: v.srv.URL + "/v1", Key: "sk-ds",
		Models: []string{"deepseek-v4-flash", "deepseek-v4-pro", "my-own-id"}}); err != nil {
		t.Fatal(err)
	}
	// no list fetched yet: nothing to keep fresh, and not asked
	if p, _ := Find("ds"); p.RefreshSchedule() != "" {
		t.Fatalf("a provider with no list fetched: schedule %q", p.RefreshSchedule())
	}
	if got := refreshDueLists(context.Background(), time.Now()); len(got) != 0 || v.asked.Load() != 0 {
		t.Fatalf("a provider with no list was asked: %v", got)
	}
	refetchRelay(t, "ds") // the editor's Fetch models
	p, _ := Find("ds")
	if p.RefreshSchedule() != KeptListEvery || p.RefreshInterval() != 6*time.Hour {
		t.Fatalf("a fetched list: schedule %q, every %s", p.RefreshSchedule(), p.RefreshInterval())
	}
	all := []string{"deepseek-v4-flash", "deepseek-v4-pro", "my-own-id"}
	if got := servedIDs(t, "ds"); !slices.Equal(sorted(got), all) {
		t.Fatalf("served at first: %v", got)
	}
	stale := *p // an editor opened now

	// DeepSeek takes Flash off; the list is fetched again after 6 hours
	v.set("deepseek-v4-pro")
	at := fetchedAt(t, "ds")
	if got := refreshDueLists(context.Background(), at.Add(5*time.Hour)); len(got) != 0 {
		t.Fatalf("asked %v before its 6 hours", got)
	}
	forgetAsked()
	if got := refreshDueLists(context.Background(), at.Add(6*time.Hour+time.Minute)); !slices.Equal(got, []string{"ds"}) {
		t.Fatalf("asked %v after its 6 hours, want [ds]", got)
	}
	p, _ = Find("ds")
	if !slices.Equal(sorted(p.Models), []string{"deepseek-v4-pro", "my-own-id"}) || !slices.Equal(p.Delisted, []string{"deepseek-v4-flash"}) {
		t.Fatalf("after the vendor took Flash off: picks %v, aside %v", p.Models, p.Delisted)
	}
	if got := servedIDs(t, "ds"); slices.Contains(got, "deepseek-v4-flash") || !slices.Contains(got, "my-own-id") {
		t.Fatalf("served after the vendor took Flash off: %v", got)
	}

	// the editor opened before saves a rename: Flash stays aside
	stale.Name = "DeepSeek (mine)"
	if err := Save(stale); err != nil {
		t.Fatal(err)
	}
	if p, _ = Find("ds"); p.Name != "DeepSeek (mine)" || slices.Contains(p.Models, "deepseek-v4-flash") || !slices.Equal(p.Delisted, []string{"deepseek-v4-flash"}) {
		t.Fatalf("a stale editor's Save: name %q, picks %v, aside %v", p.Name, p.Models, p.Delisted)
	}

	// a pick set aside: asked again soon, not one schedule later; a read
	// that fails then changes nothing
	v.mode.Store("fail")
	at = fetchedAt(t, "ds")
	forgetAsked()
	if got := refreshDueLists(context.Background(), at.Add(asideAgain+time.Minute)); !slices.Equal(got, []string{"ds"}) {
		t.Fatalf("a list that set a pick aside wasn't asked again after %s: %v", asideAgain, got)
	}
	if p, _ = Find("ds"); !slices.Equal(sorted(p.Models), []string{"deepseek-v4-pro", "my-own-id"}) || !slices.Equal(p.Delisted, []string{"deepseek-v4-flash"}) {
		t.Fatalf("after a failed read: picks %v, aside %v", p.Models, p.Delisted)
	}

	// Flash is listed again: picked and served again
	v.set("deepseek-v4-flash", "deepseek-v4-pro")
	forgetAsked()
	if got := refreshDueLists(context.Background(), at.Add(2*asideAgain+time.Minute)); !slices.Equal(got, []string{"ds"}) {
		t.Fatalf("not asked again while a pick is aside: %v", got)
	}
	if p, _ = Find("ds"); !slices.Equal(sorted(p.Models), all) || len(p.Delisted) != 0 {
		t.Fatalf("after Flash came back: picks %v, aside %v", p.Models, p.Delisted)
	}
	if got := servedIDs(t, "ds"); !slices.Equal(sorted(got), all) {
		t.Fatalf("served after Flash came back: %v", got)
	}
	// nothing aside: the next is 6 hours away again
	at = fetchedAt(t, "ds")
	forgetAsked()
	if got := refreshDueLists(context.Background(), at.Add(2*asideAgain)); len(got) != 0 {
		t.Fatalf("asked %v with nothing aside, before its 6 hours", got)
	}

	// a vendor that answers with no model: every pick stays, and served
	v.mode.Store("empty")
	forgetAsked()
	if got := refreshDueLists(context.Background(), at.Add(6*time.Hour+time.Minute)); !slices.Equal(got, []string{"ds"}) {
		t.Fatalf("asked %v after its 6 hours, want [ds]", got)
	}
	if p, _ = Find("ds"); !slices.Equal(sorted(p.Models), all) || len(p.Delisted) != 0 {
		t.Fatalf("after an empty read: picks %v, aside %v", p.Models, p.Delisted)
	}
	if got := servedIDs(t, "ds"); !slices.Equal(sorted(got), all) {
		t.Fatalf("served after an empty read: %v", got)
	}

	// "off": asked only when told, and kept as said
	v.set("deepseek-v4-pro")
	if err := SetRefreshEvery("ds", "off"); err != nil {
		t.Fatal(err)
	}
	refetchRelay(t, "ds") // told
	v.set("deepseek-v4-flash", "deepseek-v4-pro")
	forgetListsTried()
	n := v.asked.Load()
	if got := refreshDueLists(context.Background(), time.Now().Add(30*24*time.Hour)); len(got) != 0 || v.asked.Load() != n {
		t.Fatalf("a list set to off was asked: %v", got)
	}
	if p, _ = Find("ds"); p.RefreshEvery != "off" || p.RefreshInterval() != 0 {
		t.Fatalf("off kept as %q, every %s", p.RefreshEvery, p.RefreshInterval())
	}
}

// A list whose fetches keep failing (a vendor down for a day, a key it
// turns away) is asked again after listRetry, then twice as long after
// each failure, up to its schedule; a fetch that works starts it over.
func TestKeptListFailingIsAskedLessOften(t *testing.T) {
	for _, c := range []struct {
		every time.Duration
		fails int
		want  time.Duration
	}{
		{6 * time.Hour, 0, listRetry},
		{6 * time.Hour, 1, listRetry},
		{6 * time.Hour, 2, 2 * listRetry},
		{6 * time.Hour, 3, 4 * listRetry},
		{6 * time.Hour, 50, 6 * time.Hour},
		{10 * time.Minute, 3, 10 * time.Minute},
	} {
		if got := retryAfter(c.every, c.fails); got != c.want {
			t.Errorf("every %s, %d failed: retry after %s, want %s", c.every, c.fails, got, c.want)
		}
	}

	autolistHome(t)
	t.Cleanup(forgetListsTried)
	v := newVendorList(t, "deepseek-v4-pro")
	if err := Save(Provider{ID: "ds", Name: "DeepSeek", Chat: v.srv.URL + "/v1", Key: "sk-ds", Models: []string{"deepseek-v4-pro"}}); err != nil {
		t.Fatal(err)
	}
	refetchRelay(t, "ds")
	v.mode.Store("fail")
	at := fetchedAt(t, "ds").Add(6*time.Hour + time.Minute)
	for i, wait := range []time.Duration{listRetry, 2 * listRetry, 4 * listRetry} {
		if got := refreshDueLists(context.Background(), at); !slices.Equal(got, []string{"ds"}) {
			t.Fatalf("try %d: asked %v", i+1, got)
		}
		if got := refreshDueLists(context.Background(), at.Add(wait-time.Minute)); len(got) != 0 {
			t.Fatalf("after %d failed: asked again %s later, before %s", i+1, wait-time.Minute, wait)
		}
		at = at.Add(wait)
	}
	v.set("deepseek-v4-pro")
	if got := refreshDueLists(context.Background(), at); !slices.Equal(got, []string{"ds"}) {
		t.Fatalf("after 3 failed: asked %v", got)
	}
	listsFailed.Lock()
	left := listsFailed.m["ds"]
	listsFailed.Unlock()
	if left != 0 {
		t.Fatalf("a fetch that worked left %d failures counted", left)
	}
	if p, _ := Find("ds"); !slices.Equal(p.Models, []string{"deepseek-v4-pro"}) {
		t.Fatalf("picks after the failures: %v", p.Models)
	}
}
