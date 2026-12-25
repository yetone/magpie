package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
)

// The Routing page's accounts and keys counted each account's tried and
// answered over the last few requests the gateway keeps in memory, while
// the day tabs right above it counted the day's whole history — the two
// pages could disagree by orders of magnitude (#3351). The history read
// the live page already polls now carries the day's tallies, counted from
// the same files the Usage page reads, so its counts cover the day and
// not the last sixty requests.
func TestLiveHistoryTalliesTheWholeDay(t *testing.T) {
	sandboxHome(t)
	old := served.Swap(nil)
	t.Cleanup(func() { served.Store(old) })
	if err := os.MkdirAll(gateway.HistoryDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	write := func(rs []gateway.Route) {
		t.Helper()
		f, err := os.OpenFile(filepath.Join(gateway.HistoryDir(), time.Now().Local().Format("2006-01-02")+".jsonl"),
			os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		enc := json.NewEncoder(f)
		for _, r := range rs {
			if enc.Encode(r) != nil {
				t.Fatal("a route the gateway would have written")
			}
		}
		f.Close()
	}
	// ninety requests weighed and tried on one account, then ten on
	// another: the trace keeps the last sixty alone, so the live page's
	// own counting could only ever name a fraction of the busy one's day
	start := time.Now().Local().Add(-2 * time.Hour).Truncate(time.Second)
	var rs []gateway.Route
	for i := 0; i < 100; i++ {
		w := gateway.Weighed{ID: "p/A", Provider: "p", Name: "P", Kind: "account", Who: "A", Model: "m"}
		if i >= 90 {
			w = gateway.Weighed{ID: "p/B", Provider: "p", Name: "P", Kind: "account", Who: "B", Model: "m"}
		}
		try := gateway.Try{ID: w.ID, Start: start.Add(time.Duration(i) * time.Minute), Done: true, Millis: 100, Status: 200}
		if i == 0 || i == 45 { // two of the busy account's tries were turned away
			try.Status, try.Fail = 429, "rate"
		}
		rs = append(rs, gateway.Route{ID: int64(i + 1), Time: try.Start, Done: true,
			Model: "m", Provider: "p", Order: []gateway.Weighed{w}, Tries: []gateway.Try{try}})
	}
	write(rs)
	ask := func() map[string]struct {
		Tried int            `json:"tried"`
		OK    int            `json:"ok"`
		Fails map[string]int `json:"fails"`
	} {
		mux := http.NewServeMux()
		traceRoutes(mux)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/gateway/history?day=", nil))
		var out struct {
			Tallies map[string]struct {
				Tried int            `json:"tried"`
				OK    int            `json:"ok"`
				Fails map[string]int `json:"fails"`
			} `json:"tallies"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatalf("the history read: %v %s", err, w.Body)
		}
		return out.Tallies
	}
	// the page groups an account by its provider and its user, however it
	// is weighed into a request; the tallies speak the same keying
	got := ask()
	busy, quiet := got[`["p","a"]`], got[`["p","b"]`]
	if busy.Tried != 90 || busy.OK != 88 || busy.Fails["rate"] != 2 {
		t.Errorf("the busy account's day: tried %d, answered %d, fails %v", busy.Tried, busy.OK, busy.Fails)
	}
	if quiet.Tried != 10 || quiet.OK != 10 {
		t.Errorf("the quiet account's day: tried %d, answered %d", quiet.Tried, quiet.OK)
	}
	// a day that has grown since is counted again, not served stale
	try := gateway.Try{ID: "p/B", Start: start.Add(3 * time.Hour), Done: true, Millis: 50, Status: 200}
	write([]gateway.Route{{ID: 101, Time: try.Start, Done: true, Model: "m", Provider: "p",
		Order: []gateway.Weighed{{ID: "p/B", Provider: "p", Name: "P", Kind: "account", Who: "B", Model: "m"}},
		Tries: []gateway.Try{try}}})
	if got = ask(); got[`["p","b"]`].Tried != 11 {
		t.Errorf("the day grown, the quiet account's day: tried %d", got[`["p","b"]`].Tried)
	}
}

// The day's tallies name whatever was weighed today, so the live read also
// says which providers there are now, with their accounts' and keys' ids
// and the ids they had before a rename (#5895): what isn't in it leaves
// the page's Accounts and keys. A tally says which account or key it is of.
// A day asked by name carries no such list: its rows are that day's.
func TestLiveHistoryServesWhatThereIsNow(t *testing.T) {
	sandboxHome(t)
	old := served.Swap(nil)
	t.Cleanup(func() { served.Store(old) })
	save := func(id, key string, more ...string) {
		t.Helper()
		p := provider.Provider{ID: id, Name: strings.ToUpper(id), Key: key, Chat: "http://127.0.0.1:1/v1", Models: []string{"m"}}
		for _, k := range more {
			p.Keys = append(p.Keys, provider.KeyAccount{Key: k})
		}
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	ask := func(day string) (serves map[string]servedProvider, tallies map[string]gateway.Tally, body string) {
		t.Helper()
		mux := http.NewServeMux()
		traceRoutes(mux)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/gateway/history?day="+day, nil))
		var out struct {
			Serves  map[string]servedProvider `json:"serves"`
			Tallies map[string]gateway.Tally  `json:"tallies"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatalf("the history read: %v %s", err, w.Body)
		}
		return out.Serves, out.Tallies, w.Body.String()
	}
	k1, k2 := provider.KeyID("k1"), provider.KeyID("k2")
	save("p", "k1", "k2")
	save("q", "k3")
	got, _, _ := ask("")
	if p := got["p"]; p.Name != "P" || !slices.Equal(p.Accounts, []string{k1, k2}) {
		t.Errorf("a provider of two keys: %+v", p)
	}
	// the second key removed, the provider renamed, the other one deleted
	save("p", "k1")
	if err := provider.Rename("p", "p2"); err != nil {
		t.Fatal(err)
	}
	if err := provider.Delete("q"); err != nil {
		t.Fatal(err)
	}
	got, _, _ = ask("")
	if p := got["p2"]; !slices.Equal(p.Accounts, []string{k1}) || !slices.Equal(p.Was, []string{"p"}) {
		t.Errorf("one key left, and renamed: %+v", p)
	}
	for _, id := range []string{"p", "q"} {
		if _, ok := got[id]; ok {
			t.Errorf("%s is still said to be there: %+v", id, got)
		}
	}
	// a tally of the day says which key it is of
	if err := os.MkdirAll(gateway.HistoryDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Local()
	line, _ := json.Marshal(gateway.Route{ID: 1, Time: now, Done: true, Model: "m", Provider: "p",
		Order: []gateway.Weighed{{ID: "p#" + k2, Provider: "p", Name: "P", Kind: "key", Model: "m", AccountID: k2}}})
	if err := os.WriteFile(filepath.Join(gateway.HistoryDir(), now.Format("2006-01-02")+".jsonl"), append(line, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, tallies, body := ask(""); tallies["p#"+k2].AccountID != k2 {
		t.Errorf("the removed key's tally doesn't say whose it is: %s", body)
	}
	if _, _, body := ask("2026-11-10"); strings.Contains(body, `"serves"`) {
		t.Errorf("a day's read carries what there is now: %s", body)
	}
	// a list that can't be read says nothing of who is gone
	for _, f := range []string{provider.Path(), provider.Path() + ".bak"} {
		if err := os.WriteFile(f, []byte("{"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if got, _, body := ask(""); got != nil {
		t.Errorf("an unreadable providers.json is told as the providers there are: %s", body)
	}
}
