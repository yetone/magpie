package gateway

import (
	"bufio"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

// A key is rotated because its old value got out: whoever opened the
// route events or the usage stream with it was told every request made
// here for as long as they kept the connection open. Both end now once the
// key is rotated, or once a key held to nothing is held to a budget: one
// held to it from the start is refused the one and told its own calls
// alone by the other.
func TestStreamsEndWhenTheirKeyIsRotatedOrHeld(t *testing.T) {
	change := map[string]func(k access.Key) error{
		"rotated": func(k access.Key) error {
			_, err := access.Update("rotate-key", access.Change{Key: k.ID})
			return err
		},
		"held to a budget": func(k access.Key) error {
			_, err := access.Update("limit-key", access.Change{Key: k.ID, Limit: &access.Limit{Period: "day", Cost: 1}})
			return err
		},
	}
	for name, do := range change {
		t.Run("route events, "+name, func(t *testing.T) {
			fresh(t)
			streamCheckedEachTime(t)
			k, key := displayKey(t)
			s := New()
			srv := httptest.NewServer(lanGuard(s.Handler()))
			t.Cleanup(srv.Close)
			scan := bufio.NewScanner(activityStream(t, srv.URL, key, activitySnapshot(t, srv.URL, key).Cursor).Body)
			s.trace.begin(Route{Time: time.Now(), Agent: "codex"})
			mustActivity(t, scan)
			if err := do(k); err != nil {
				t.Fatal(err)
			}
			s.trace.begin(Route{Time: time.Now(), Agent: "claude"}) // wakes the stream
			if ev, ok := nextActivity(t, scan); ok {
				t.Fatalf("a stream of a key %s since is told another request: %+v", name, ev)
			}
		})
		t.Run("usage, "+name, func(t *testing.T) {
			fresh(t)
			t.Setenv("MAGPIE_ADDR", "")
			usage.ResetFeedForTest()
			t.Cleanup(usage.ResetFeedForTest)
			streamCheckedEachTime(t)
			k, key := displayKey(t)
			srv := httptest.NewServer(lanGuard(New().Handler()))
			t.Cleanup(srv.Close)
			row := func() { // a request turned away is a row too
				res, err := http.Post(srv.URL+"/v1/chat/completions", "application/json", strings.NewReader(`{"model":"nobody/unknown-model","messages":[{"role":"user","content":"hi"}]}`))
				if err != nil {
					t.Fatal(err)
				}
				res.Body.Close()
			}
			res := openUsageStream(t, srv.URL+"/v1/magpie/usage/requests?stream=1", "", "Authorization", "Bearer "+key)
			if res.StatusCode != http.StatusOK {
				t.Fatal(res.Status)
			}
			events := usageEvents(t, res.Body)
			row()
			nextRows(t, events, "before the key was changed")
			if err := do(k); err != nil {
				t.Fatal(err)
			}
			row()
			select {
			case ev, ok := <-events:
				if ok {
					t.Fatalf("a stream of a key %s since is told another request: %s %s", name, ev.name, ev.raw)
				}
			case <-time.After(routeEventsBeat - 3*time.Second):
				t.Fatalf("a stream of a key %s since is still open", name)
			}
		})
	}
}

// The sharing key of an older magpie's Settings, which couldn't be written
// to the store, opens a stream that goes on as any key's does.
func TestStreamOfASharingKeyNotInTheStoreGoesOn(t *testing.T) {
	fresh(t)
	streamCheckedEachTime(t)
	const key = "mp-from-an-older-magpie"
	if err := settings.Edit(func(s *settings.Settings) error {
		s.LAN, s.LANKey, s.LANKeyID = true, key, ""
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if who, err := access.Check(key); err != nil || !access.Current(who) {
		t.Fatalf("the sharing key of an older magpie isn't taken as current: %v", err)
	}
	s := New()
	srv := httptest.NewServer(lanGuard(s.Handler()))
	t.Cleanup(srv.Close)
	scan := bufio.NewScanner(activityStream(t, srv.URL, key, activitySnapshot(t, srv.URL, key).Cursor).Body)
	for range 2 {
		s.trace.begin(Route{Time: time.Now(), Agent: "codex"})
		mustActivity(t, scan)
	}
}

// streamCheckedEachTime has a stream ask at every change whether its key
// is still on.
func streamCheckedEachTime(t *testing.T) {
	t.Helper()
	was := routeEventsRecheck
	routeEventsRecheck = 0
	t.Cleanup(func() { routeEventsRecheck = was })
}
