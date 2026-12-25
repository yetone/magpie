package usageapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// The window reads a Remote magpie's usage as its state goes (#6211): not
// let by its key, said as that and nothing listed; let, its calls beside
// this computer's, its provider by its name there; the computer off, its
// last known calls stay, with their time; the key turned off again, they
// go; and one too old to tell is said as that. A page asked in between
// never waits for it.
func TestReadRemotes(t *testing.T) {
	home := t.TempDir()
	for k, v := range map[string]string{"HOME": home, "USERPROFILE": home, "XDG_CONFIG_HOME": filepath.Join(home, ".config"), "XDG_CACHE_HOME": filepath.Join(home, ".cache")} {
		t.Setenv(k, v)
	}
	wasWait := remoteWait
	remoteWait = map[string]time.Duration{}
	t.Cleanup(func() {
		remotes.wg.Wait()
		remoteWait, remotes.of = wasWait, map[string]*remoteRead{}
	})
	const studio = "bbbb0000bbbb0000"
	var mode atomic.Value
	mode.Store("off")
	var asked atomic.Int32
	hold, older, rest := make(chan struct{}), make(chan struct{}, 1), make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != provider.RemoteUsagePath {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		asked.Add(1)
		switch mode.Load() {
		case "off":
			w.WriteHeader(http.StatusForbidden)
			json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": provider.KeyUsageCode}})
		case "old":
			w.WriteHeader(http.StatusNotFound)
		case "unread":
			w.WriteHeader(http.StatusServiceUnavailable)
		case "held":
			<-hold
			fallthrough
		default:
			if mode.Load() == "in steps" && r.URL.Query().Get("to") < time.Now().AddDate(0, 0, -1).Format(time.DateOnly) {
				select {
				case older <- struct{}{}:
				default:
				}
				<-rest
			}
			q := r.URL.Query()
			a := usage.RemoteAnswer{Computer: studio, Name: "studio.local", From: q.Get("from"), To: q.Get("to"), Days: []usage.RemoteDay{}, Providers: map[string]usage.RemoteFace{"work-1": {Name: "Work plan", Preset: "deepseek"}}}
			now := time.Now()
			if day := now.Format(time.DateOnly); a.From <= day && day <= a.To {
				a.Days = append(a.Days, usage.RemoteDay{Day: day, Calls: []usage.RemoteCall{{Time: now, Agent: "claude", Provider: "work-1", Model: "m", Input: 7, Status: 200}}})
			}
			json.NewEncoder(w).Encode(a)
		}
	}))
	t.Cleanup(srv.Close)
	if err := provider.Save(provider.Provider{ID: "studio", Name: "Studio", Preset: provider.RemoteMagpiePreset, Anthropic: srv.URL, Key: "sk-magpie-0123456789", Models: []string{"m"}}); err != nil {
		t.Fatal(err)
	}
	// look is the page read, then what it is read again once the Remote
	// magpie has answered
	look := func(as string) (RemoteState, Ledger) {
		t.Helper()
		mode.Store(as)
		ReadRemotes()
		remotes.wg.Wait()
		s := ReadRemotes()
		remotes.wg.Wait()
		if len(s) != 1 || s[0].Provider != "studio" || s[0].Name != "Studio" {
			t.Fatalf("%s: %+v", as, s)
		}
		return s[0], LedgerPage(usage.All, usage.Filter{}, 0, 100)
	}
	if s, l := look("off"); s.State != RemoteOff || s.Computer != "" || s.At != nil || s.Key != access.Masked("sk-magpie-0123456789") || l.Total != 0 || len(l.Computers) != 0 {
		t.Errorf("not let: %+v, %d calls, %+v", s, l.Total, l.Computers)
	}
	if s, l := look("old"); s.State != RemoteOld || l.Total != 0 {
		t.Errorf("too old: %+v, %d calls", s, l.Total)
	}
	mode.Store("held")
	if s := ReadRemotes(); !s[0].Reading {
		t.Errorf("the days on their way aren't said to be: %+v", s)
	}
	close(hold)
	remotes.wg.Wait()
	s, l := look("on")
	if s.State != RemoteOK || s.Key != "" || s.Computer != studio || s.At != nil || s.Reading {
		t.Errorf("let: %+v", s)
	}
	if l.Total != 1 || l.Rows[0].ComputerName != "Studio" || l.Rows[0].ProviderName != "Work plan" || len(l.Computers) != 2 {
		t.Fatalf("let: %+v, computers %+v", l.Rows, l.Computers)
	}
	if want := provider.Preset("deepseek").Icon; l.Providers[0].Name != "Work plan" || l.Providers[0].Icon != want {
		t.Errorf("its provider is %+v, want the icon %s", l.Providers[0], want)
	}
	// good for a minute: the page drawn again asks nothing
	n := asked.Load()
	if look("on"); asked.Load() != n {
		t.Errorf("asked %d times more within a minute", asked.Load()-n)
	}
	// a minute on, with the computer off
	stale := func() {
		t.Helper()
		b := usage.RemoteAnswer{Computer: studio, Name: "studio.local", From: time.Now().Format(time.DateOnly), To: time.Now().Format(time.DateOnly), Days: []usage.RemoteDay{{Day: time.Now().Format(time.DateOnly), Calls: []usage.RemoteCall{{Time: time.Now(), Agent: "claude", Provider: "work-1", Model: "m", Input: 7, Status: 200}}}}}
		if _, err := usage.KeepRemote("studio", "Studio", b.To, b, time.Now().Add(-2*time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	stale()
	for _, as := range []string{"unread", "old"} {
		if s, l := look(as); s.State != RemoteAway || s.At == nil || s.Computer != studio || l.Total != 1 {
			t.Errorf("%s: %+v, %d calls; want its last known one, with its time", as, s, l.Total)
		}
	}
	if s, l := look("off"); s.State != RemoteOff || s.Computer != "" || l.Total != 0 || len(l.Computers) != 0 {
		t.Errorf("turned off again: %+v, %d calls", s, l.Total)
	}
	// let again: the newest days are shown while the older ones are on their
	// way, and it is no longer said not to be
	mode.Store("in steps")
	ReadRemotes()
	<-older
	if s := ReadRemotes(); s[0].State != RemoteOK || !s[0].Reading || s[0].Computer != studio {
		t.Errorf("the older days on their way: %+v", s)
	}
	close(rest)
	remotes.wg.Wait()
	// then removed here
	if _, l := look("on"); l.Total != 1 {
		t.Fatalf("let again: %d calls", l.Total)
	}
	if err := provider.Delete("studio"); err != nil {
		t.Fatal(err)
	}
	if s := ReadRemotes(); len(s) != 0 {
		t.Errorf("removed: %+v", s)
	}
	if l := LedgerPage(usage.All, usage.Filter{}, 0, 100); l.Total != 0 {
		t.Errorf("removed, its %d calls stay", l.Total)
	}
}
