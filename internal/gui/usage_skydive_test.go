package gui

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// The Usage page's Skydive allowances (#11412): the accounts asked for and
// no other, once for each Codex reading, null for a share ChatGPT didn't
// tell; nothing asked with Skydive off, for ?kept=1 but after a Codex read
// the user asked for, or for a page opened from another computer, which is
// told none.
func TestUsageSkydiveRoute(t *testing.T) {
	sandboxHome(t)
	skyAccounts(t)
	var codex, skydive atomic.Int32
	var slow atomic.Pointer[chan struct{}] // what a Skydive answer waits for
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path != "/backend-api/wham/usage":
			w.WriteHeader(http.StatusNotFound)
		case r.URL.Query().Get("source") == "skydive":
			skydive.Add(1)
			if c := slow.Load(); c != nil {
				select {
				case <-*c:
				case <-r.Context().Done():
				}
			}
			fmt.Fprint(w, `{"rate_limit":{"primary_window":{"used_percent":38,"limit_window_seconds":604800,"reset_after_seconds":86400,"is_trial":true},"secondary_window":{"limit_window_seconds":2592000}}}`)
		default:
			codex.Add(1)
			fmt.Fprint(w, `{"plan_type":"pro","rate_limit":{"primary_window":{"used_percent":12,"limit_window_seconds":18000,"reset_after_seconds":3600}}}`)
		}
	}))
	t.Cleanup(up.Close)
	old := provider.CodexBase
	provider.CodexBase = up.URL + "/backend-api/codex"
	t.Cleanup(func() { provider.CodexBase = old })
	t.Cleanup(provider.PaceForTest(0, 0))
	t.Cleanup(func() { provider.ReadsOutEnded(time.Minute) }) // none reads the next test's folders
	turn := func(on bool) {
		t.Helper()
		if err := settings.SetSkydive(on); err != nil {
			t.Fatal(err)
		}
	}
	mux := http.NewServeMux()
	usageRoutes(mux, folderOnly{})
	web := http.NewServeMux()
	usageRoutes(web, webHost{})
	get := func(on http.Handler, query, from string) (us []provider.SkydiveUsage, body string) {
		t.Helper()
		r := httptest.NewRequest("GET", "/api/usage/skydive?"+query, nil)
		if from != "" {
			r.RemoteAddr = from
		}
		w := httptest.NewRecorder()
		on.ServeHTTP(w, r)
		if err := json.Unmarshal(w.Body.Bytes(), &us); w.Code != 200 || err != nil {
			t.Fatalf("%q: %d %s (%v)", query, w.Code, w.Body, err)
		}
		return us, w.Body.String()
	}
	readCodex := func() {
		t.Helper()
		was := codex.Load()
		provider.RefreshUsage(t.Context(), "codex", "a@example.com")
		if codex.Load() == was {
			t.Fatal("Codex's allowance wasn't read")
		}
	}
	const a, both = "user=A@example.com", "user=a@example.com&user=b@example.com&user=gone@example.com"

	provider.LoginUsage(t.Context(), "codex") // both accounts', by a timer
	if codex.Load() != 2 {
		t.Fatalf("Codex's allowance was read %d times", codex.Load())
	}
	if us, body := get(mux, a, ""); len(us) != 0 || body[0] != '[' || skydive.Load() != 0 {
		t.Errorf("with Skydive off: %s, asked %d times", body, skydive.Load())
	}
	turn(true)
	if us, _ := get(mux, a+"&kept=1", ""); len(us) != 1 || !us[0].Unknown || skydive.Load() != 0 {
		t.Errorf("?kept=1: %+v, asked %d times", us, skydive.Load())
	}
	if us, body := get(web, a, "192.168.1.9:5000"); len(us) != 0 || body[0] != '[' || skydive.Load() != 0 {
		t.Errorf("a page on another computer: %s, asked %d times", body, skydive.Load())
	}
	for range 3 {
		us, body := get(mux, both, "")
		if len(us) != 2 || us[0].User != "a@example.com" || us[1].User != "b@example.com" || len(us[0].Windows) != 2 || len(us[1].Windows) != 2 {
			t.Fatalf("told %s", body)
		}
		week, month := us[0].Windows[0], us[0].Windows[1]
		if us[0].Unknown || week.Name != "7 days" || week.Used == nil || *week.Used != 38 || !week.Trial || week.ResetsAt == nil || month.Used != nil || month.Trial {
			t.Errorf("told %s", body)
		}
	}
	if n := skydive.Load(); n != 2 {
		t.Errorf("asked %d times after one Codex reading of each, want 2", n)
	}
	if us, body := get(web, a, "192.168.1.9:5000"); len(us) != 0 {
		t.Errorf("a page on another computer is told what was read: %s", body)
	}
	if us, _ := get(web, a, "127.0.0.1:5000"); len(us) != 1 || len(us[0].Windows) != 2 {
		t.Errorf("a page on this computer is told %+v", us)
	}
	readCodex()
	for range 2 {
		get(mux, a+"&kept=1", "")
	}
	if n := skydive.Load(); n != 3 {
		t.Errorf("asked %d times after the user refreshed one, want 3", n)
	}
	// an answer slower than the page waits for: it is told to ask again
	let := make(chan struct{})
	slow.Store(&let)
	readCodex()
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/usage/skydive?"+a, nil).WithContext(ctx))
	if w.Code != 200 || w.Header().Get("X-Magpie-Reading") != "1" {
		t.Errorf("while it is read: %d %v %s", w.Code, w.Header(), w.Body)
	}
	close(let)
	if us, body := get(mux, a, ""); len(us) != 1 || len(us[0].Windows) != 2 || skydive.Load() != 4 {
		t.Errorf("once it is in: %s, asked %d times", body, skydive.Load())
	}
	turn(false)
	readCodex()
	if us, _ := get(mux, a, ""); len(us) != 0 || skydive.Load() != 4 {
		t.Errorf("turned off again: %+v, asked %d times", us, skydive.Load())
	}
}
