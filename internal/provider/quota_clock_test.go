package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/agentenv"
	"github.com/yetone/magpie/internal/settings"
)

// oneOpenCodeGo saves one OpenCode Go key, whose plan's window the vendor
// (a fake) answers, and says how many times it was asked.
func oneOpenCodeGo(t *testing.T) *atomic.Int32 {
	t.Helper()
	isolate(t)
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(h, ".local", "share"))
	t.Setenv("PATH", h)
	for _, v := range agentenv.Vars {
		t.Setenv(v, "")
	}
	var asked atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Host")+r.URL.Path == "opencode.ai/zen/go/v1/usage" {
			asked.Add(1)
			w.Write([]byte(`{"usage":{"rolling":{"percent":5,"resetsAt":"2099-09-25T20:00:00Z"}}}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(srv.Close)
	old := http.DefaultClient.Transport
	http.DefaultClient.Transport = rewrite{srv}
	t.Cleanup(func() { http.DefaultClient.Transport = old })
	if err := Save(Provider{ID: "go", Name: "OpenCode Go", Chat: "https://opencode.ai/zen/go/v1", Key: "go-k"}); err != nil {
		t.Fatal(err)
	}
	was := quotasReadAt.Load()
	quotasReadAt.Store(0)
	t.Cleanup(func() { quotasReadAt.Store(was); forgetPlanQuotas() })
	return &asked
}

// staleCaches makes every reading kept older than the caches' minute, as
// it is between two reads on a timer of minutes.
func staleCaches() {
	planQuotaCache.Lock()
	planQuotaCache.at = planQuotaCache.at.Add(-2 * time.Minute)
	planQuotaCache.Unlock()
	keyBalanceCache.Lock()
	keyBalanceCache.at = keyBalanceCache.at.Add(-2 * time.Minute)
	keyBalanceCache.Unlock()
	subscriptionUsageCache.Lock()
	subscriptionUsageCache.at = subscriptionUsageCache.at.Add(-2 * time.Minute)
	subscriptionUsageCache.Unlock()
}

func goCard(t *testing.T, qs []SubscriptionQuota) {
	t.Helper()
	for _, q := range qs {
		if q.Provider == "go" && len(q.Windows) > 0 && q.Windows[0].Used == 5 {
			return
		}
	}
	t.Fatalf("no OpenCode Go card at 5%%: %+v", qs)
}

// Axel Burks on Discord: the menu bar's number, the alerts and the
// background refresh each read on an interval of their own, and share one
// clock. A read any of them made within another's interval serves that
// one from what was kept, so turning several on reads the vendors at the
// shortest interval, not at each.
func TestTimedReadsShareOneClock(t *testing.T) {
	asked := oneOpenCodeGo(t)
	bg := context.Background()

	// the first read on a timer goes out: nothing was read before
	goCard(t, Quotas(ReadEvery(bg, 5*time.Minute)))
	if n := asked.Load(); n != 1 {
		t.Fatalf("the first read asked OpenCode %d times, want 1", n)
	}

	// minutes on, another timer of 5 minutes (the alerts' after the
	// background's): its interval is covered, so what was kept stands,
	// stale as the caches' minute has it
	staleCaches()
	quotasReadAt.Store(time.Now().Add(-2 * time.Minute).UnixNano())
	goCard(t, Quotas(ReadEvery(bg, 5*time.Minute)))
	if n := asked.Load(); n != 1 {
		t.Fatalf("a read 2 minutes ago covers a 5-minute timer, and OpenCode was asked %d more times", n-1)
	}

	// a 1-minute timer (the menu bar's) isn't covered by it: it reads
	goCard(t, Quotas(ReadEvery(bg, time.Minute)))
	if n := asked.Load(); n != 2 {
		t.Fatalf("a read 2 minutes ago doesn't cover a 1-minute timer: OpenCode asked %d times, want 2", n)
	}
	// and that read is now the clock's: the 5-minute timer waits on it
	staleCaches()
	goCard(t, Quotas(ReadEvery(bg, 5*time.Minute)))
	if n := asked.Load(); n != 2 {
		t.Fatalf("the menu bar's read just now covers the alerts', and OpenCode was asked %d more times", n-2)
	}

	// a read on no timer (the Usage page's own refresh) goes as ever
	goCard(t, Quotas(bg))
	if n := asked.Load(); n != 3 {
		t.Fatalf("a read on no timer asked OpenCode %d times in all, want 3", n)
	}
}

// The tray panel's Allowances opened with the background refresh on
// (KeptOnly) show what was read last at once, however old, and ask no
// vendor; with nothing read yet since magpie started, they are read.
func TestKeptOnlyAsksNoVendor(t *testing.T) {
	asked := oneOpenCodeGo(t)
	bg := context.Background()

	goCard(t, Quotas(KeptOnly(bg)))
	if n := asked.Load(); n != 1 {
		t.Fatalf("nothing kept yet: OpenCode asked %d times, want 1", n)
	}
	staleCaches()
	goCard(t, Quotas(KeptOnly(bg)))
	if n := asked.Load(); n != 1 {
		t.Fatalf("kept only, and OpenCode was asked %d more times", n-1)
	}
	// and it isn't taken for a read: the timers still read on theirs
	if at := quotasReadAt.Load(); at != 0 {
		t.Fatalf("a kept read set the clock to %v", time.Unix(0, at))
	}
}

func setQuotaEvery(t *testing.T, every int, reads string) {
	t.Helper()
	s := settings.Load()
	s.QuotaEvery, s.QuotaReads = every, reads
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
}

// The background refresh is off unless set, refused at a value Settings
// doesn't offer, and off while allowances are read only when asked (#1518),
// which would hold every read it made.
func TestQuotaEvery(t *testing.T) {
	oneOpenCodeGo(t)
	t.Cleanup(func() { setQuotaEvery(t, 0, "") })
	if d := QuotaEvery(); d != 0 {
		t.Fatalf("by default the background refresh is every %v, want off", d)
	}
	setQuotaEvery(t, 15, "")
	if d := QuotaEvery(); d != 15*time.Minute {
		t.Fatalf("set to 15, the background refresh is every %v", d)
	}
	setQuotaEvery(t, 15, "asked")
	if d := QuotaEvery(); d != 0 {
		t.Fatalf("read only when asked, the background refresh is every %v, want off", d)
	}
	s := settings.Load()
	s.QuotaEvery, s.QuotaReads = 7, ""
	if err := settings.Save(s); err == nil {
		t.Fatal("a background refresh every 7 minutes, which Settings doesn't offer, was saved")
	}
}

// KeepQuotasRead reads on its interval once set, and tells the menu bar
// when it did (toldUsage), so it shows the new reading.
func TestKeepQuotasReadReads(t *testing.T) {
	asked := oneOpenCodeGo(t)
	setQuotaEvery(t, 5, "")
	t.Cleanup(func() { setQuotaEvery(t, 0, "") })
	told := make(chan struct{}, 8)
	OnSubscriptionUsage(func() {
		select {
		case told <- struct{}{}:
		default:
		}
	})
	t.Cleanup(func() { OnSubscriptionUsage(nil) })
	oldFirst, oldUnit := quotaEveryFirst, quotaEveryUnit
	quotaEveryFirst, quotaEveryUnit = time.Millisecond, time.Millisecond
	t.Cleanup(func() { quotaEveryFirst, quotaEveryUnit = oldFirst, oldUnit })

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); KeepQuotasRead(ctx, nil) }()
	t.Cleanup(func() { cancel(); <-done })
	// two reads, each after the clock's interval ran out, the caches
	// made stale between them as minutes would
	for want := int32(1); want <= 2; want++ {
		deadline := time.After(30 * time.Second)
		for asked.Load() < want {
			select {
			case <-told:
				staleCaches()
			case <-deadline:
				t.Fatalf("the background refresh asked OpenCode %d times, want %d", asked.Load(), want)
			}
		}
	}
}
