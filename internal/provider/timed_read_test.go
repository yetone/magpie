package provider

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/testenv"
)

// timedWorld is the fake plugin as provider id, signed in with one
// account: what each usage read asked its vendor for ("timed", "asked",
// "" for neither), and hold, called while a read is under way.
func timedWorld(t *testing.T, id string, hold func(timed bool)) (ctx context.Context, l Login, reads func() []string) {
	t.Helper()
	bun := testenv.Bun(t)
	claudeHome(t)
	t.Setenv("MAGPIE_BUN", bun)
	t.Setenv("FAKE_ID", id)
	var mu sync.Mutex
	var got []string
	vendor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		how := ""
		for _, k := range []string{"timed", "asked"} {
			if r.URL.Query().Get(k) != "" {
				how += k
			}
		}
		mu.Lock()
		got = append(got, how)
		n := len(got)
		mu.Unlock()
		if hold != nil {
			hold(how == "timed")
		}
		// each read tells its own number, to see whose reading is kept
		fmt.Fprintf(w, `{"plan":"Pro","windows":[{"name":"Credits","used":%d,"resetsAt":%q,"span":2592000}]}`, n, time.Now().Add(72*time.Hour).UTC().Format(time.RFC3339))
	}))
	t.Cleanup(vendor.Close)
	t.Setenv("FAKE_USAGE", vendor.URL)
	t.Cleanup(plugin.Settle)
	forget := func() {
		loginUsageCache.Lock()
		loginUsageCache.m, loginUsageCache.pending = nil, nil
		loginUsageCache.Unlock()
		lastQuotas.Lock()
		lastQuotas.m, lastQuotas.loaded = nil, false
		lastQuotas.Unlock()
	}
	forget()
	t.Cleanup(forget)
	c, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	t.Cleanup(cancel)
	abs, _ := filepath.Abs("../plugin/testdata/fake/index.js")
	if _, err := plugin.Add(c, abs); err != nil {
		t.Fatal(err)
	}
	k, err := plugin.Import(c, id, map[string]any{"type": "oauth", "refresh": "r", "access": "a", "expires": 9e15, "accountId": "me@fake"})
	if err != nil {
		t.Fatal(err)
	}
	l = Login{Agent: "plugin:" + id, User: "me@fake"}
	saveLogins(t, savedLogin{Agent: l.Agent, User: l.User, Home: k, On: true})
	if _, err := plugin.Providers(c); err != nil {
		t.Fatal(err)
	}
	return c, l, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(got)
	}
}

func creditsUsed(t *testing.T, e loginUsageEntry) float64 {
	t.Helper()
	if e.read.Error != "" || len(e.read.Windows) != 1 {
		t.Fatalf("the reading: %+v", e.read)
	}
	return e.read.Windows[0].Used
}

// WorkBuddy's plugin is told which reads magpie makes by itself, and asks
// for less on those (#2156). A refresh the user presses is read whole: one
// magpie read by itself seconds ago doesn't answer it.
func TestWorkBuddyRefreshIsNotAnsweredByATimedRead(t *testing.T) {
	for _, id := range []string{"workbuddy", "workbuddy-ai"} {
		t.Run(id, func(t *testing.T) {
			ctx, l, reads := timedWorld(t, id, nil)
			for i, step := range []struct {
				ctx  context.Context
				used float64
				want []string
			}{
				{ctx, 1, []string{"timed"}},
				{ctx, 1, []string{"timed"}},            // within the minute
				{Asked(ctx), 2, []string{"timed", ""}}, // the user's refresh
				{Asked(ctx), 2, []string{"timed", ""}}, // and again, within the minute
				{ctx, 2, []string{"timed", ""}},        // it is good for magpie too
			} {
				if used := creditsUsed(t, loginReading(step.ctx, l)); used != step.used || !slices.Equal(reads(), step.want) {
					t.Fatalf("step %d: reading %v, reads %q; want %v, %q", i, used, reads(), step.used, step.want)
				}
			}
		})
	}
}

// A refresh pressed while magpie's own read is under way is a read of its
// own, and the one kept, whichever ends last.
func TestWorkBuddyRefreshDoesNotJoinATimedRead(t *testing.T) {
	under, let := make(chan struct{}), make(chan struct{})
	ctx, l, reads := timedWorld(t, "workbuddy", func(timed bool) {
		if timed {
			close(under)
			<-let
		}
	})
	var once sync.Once
	letGo := func() { once.Do(func() { close(let) }) }
	defer letGo()
	own := make(chan loginUsageEntry, 1)
	go func() { own <- loginReading(ctx, l) }()
	select {
	case <-under:
	case e := <-own:
		t.Fatalf("magpie's own read wasn't marked timed: %+v, reads %q", e.read, reads())
	}
	if used := creditsUsed(t, loginReading(Asked(ctx), l)); used != 2 {
		t.Fatalf("the refresh got reading %v, want its own", used)
	}
	letGo()
	// begun before the refresh, it is told the newer reading (keepReading)
	if used := creditsUsed(t, <-own); used != 2 {
		t.Fatalf("magpie's own read got reading %v, want the refresh's", used)
	}
	if used := creditsUsed(t, loginReading(ctx, l)); used != 2 {
		t.Fatalf("kept: reading %v, want the refresh's", used)
	}
	if want := []string{"timed", ""}; !slices.Equal(reads(), want) {
		t.Fatalf("reads %q, want %q", reads(), want)
	}
}

// Another plugin isn't told, and its vendor isn't asked twice in a minute.
func TestOtherPluginsReadsAreNotTimed(t *testing.T) {
	ctx, l, reads := timedWorld(t, "fakeco", nil)
	loginReading(ctx, l)
	if used := creditsUsed(t, loginReading(Asked(ctx), l)); used != 1 || !slices.Equal(reads(), []string{""}) {
		t.Fatalf("reading %v, reads %q", used, reads())
	}
}
