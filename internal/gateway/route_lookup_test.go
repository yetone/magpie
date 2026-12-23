package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
)

// GET /v1/magpie/route?id= says why a request went where it did (#10922):
// each account or key it was to be tried on, in order and by its pin, what
// each try got, who rests for it and where the time went. redact=1 takes
// out who the accounts are and what a vendor's error says of a person, and
// a key held to some models is told none of it.
func TestRouteLookupTellsWhy(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Header.Get("Authorization") == "Bearer k-limited" {
			w.WriteHeader(http.StatusTooManyRequests)
			io.WriteString(w, `{"error":{"message":"rate limited for ops@kelvarn.io from 93.184.216.34, see /Users/kelvarn/log"}}`)
			return
		}
		io.WriteString(w, `{"id":"ok","model":"m","choices":[{"message":{"role":"assistant","content":"hi"}}],"usage":{"prompt_tokens":3,"completion_tokens":1}}`)
	}))
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "rk", Name: "RK", Routing: provider.Ordered, Key: "k-limited", KeyName: "bob@kelvarn.io",
		Keys: []provider.KeyAccount{{Name: "carol@kelvarn.io", Key: "k-ok"}}, Models: []string{"m"}, Chat: up.URL + "/v1"}); err != nil {
		t.Fatal(err)
	}
	keys, secrets := newCaller(t, "held to a model")
	if _, err := access.Update("models-key", access.Change{Key: keys[0].ID, Models: []string{"rk/*"}}); err != nil {
		t.Fatal(err)
	}
	s := New()
	h := lanGuard(s.Handler())
	const here = "127.0.0.1:5000"
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"rk/m","reasoning_effort":"high","messages":[{"role":"user","content":"hi"}]}`))
	req.Header.Set("Authorization", "Bearer "+secrets[0])
	req.RemoteAddr = here
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	routes := s.Trace(t.Context(), 0, 0).Routes
	if len(routes) != 1 {
		t.Fatalf("%d routes", len(routes))
	}
	id := strconv.FormatInt(routes[0].ID, 10)
	ask := func(from, key, more string) (SessionRoute, string) {
		t.Helper()
		r := httptest.NewRequest("GET", "http://127.0.0.1:3425/v1/magpie/route?id="+id+more, nil)
		r.RemoteAddr = from
		if key != "" {
			r.Header.Set("Authorization", "Bearer "+key)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		var out struct{ Route SessionRoute }
		if err := json.Unmarshal(w.Body.Bytes(), &out); w.Code != 200 || err != nil {
			t.Fatalf("%d %v %s", w.Code, err, w.Body)
		}
		return out.Route, w.Body.String()
	}
	pins := []string{"rk/" + provider.KeyID("k-limited"), "rk/" + provider.KeyID("k-ok")}

	r, _ := ask(here, "", "")
	if len(r.Order) != 2 || r.Order[0].Account != pins[0] || r.Order[1].Account != pins[1] || r.Order[0].Who != "bob@kelvarn.io" || r.Order[0].Model != "rk/m" || r.Order[0].Rest != nil {
		t.Errorf("order: %+v", r.Order)
	}
	if len(r.Tries) != 2 || r.Tries[0].Account != pins[0] || r.Tries[1].Account != pins[1] || !strings.Contains(r.Tries[0].Error, "ops@kelvarn.io") {
		t.Fatalf("tries: %+v", r.Tries)
	}
	if x := r.Tries[0].Rest; x == nil || x.Why != failRate || x.Status != 429 || !x.Until.After(time.Now()) {
		t.Errorf("the first key's rest: %+v", x)
	}
	if r.Affinity == nil || r.Affinity.Why == "" {
		t.Errorf("affinity: %+v", r.Affinity)
	}
	if want := routes[0]; r.Sent != want.Sent || r.Own != want.Own || r.Retried != want.Retried || r.Millis != want.Millis {
		t.Errorf("times: sent %d own %d retried %d in all %d; the trace has %d %d %d %d", r.Sent, r.Own, r.Retried, r.Millis, want.Sent, want.Own, want.Retried, want.Millis)
	}

	r, body := ask(here, "", "&redact=1")
	if strings.Contains(body, "kelvarn") || strings.Contains(body, "93.184") {
		t.Errorf("redacted, it still names someone: %s", body)
	}
	if len(r.Order) != 2 || r.Order[0].Account != pins[0] || r.Tries[1].Account != pins[1] || !strings.Contains(r.Tries[0].Error, "rate limited for ") {
		t.Errorf("redacted, it no longer tells the two apart or what went wrong: %s", body)
	}

	// the key it was asked with is told of its own request, not of the accounts
	r, body = ask("192.168.1.9:5000", secrets[0], "")
	if len(r.Tries) != 2 || r.Tries[0].Fail != failRate {
		t.Errorf("a held key's own route: %s", body)
	}
	if len(r.Order)+len(r.Left) > 0 || strings.Contains(body, "kelvarn.io") || strings.Contains(body, provider.KeyID("k-ok")) || r.Tries[0].Rest != nil {
		t.Errorf("a held key was told of the accounts: %s", body)
	}
}

// Those left out are each told with why, and a member resting as the
// request came with its rest.
func TestRouteLookupSaysWhyEachWasLeftOut(t *testing.T) {
	until := time.Now().Add(time.Hour)
	r := Route{
		Order: []Weighed{{ID: "a", Provider: "p", AccountID: "1", Model: "m", Known: true, Used: 40}, {ID: "b", Provider: "p", AccountID: "2", Model: "m", Rest: &Rest{Why: failQuota, By: "window", Until: until}}},
		Left: []Weighed{{Provider: "p", Model: "m", NoCredits: true}, {Provider: "p", Model: "m", Unread: "x"}, {Provider: "p", Model: "m", Budget: true, Capped: 100}, {Provider: "p", Model: "m", SpendCap: 5, Capped: 100},
			{Provider: "p", Model: "m", Budget: true, Capped: 100, SpendUnread: "x"}, {Provider: "p", Model: "m", SpendCap: 5, Capped: 100, SpendUnread: "x"}, {Provider: "p", Model: "m", Capped: 40, CapPace: true},
			{Provider: "p", Model: "m", Capped: 80}, {Provider: "p", Model: "m", Barred: true}, {Provider: "p", Model: "m", Held: true}, {Provider: "p", Model: "m", StandIn: true},
			{Provider: "p", Model: "m", Window: 1000}, {Provider: "p", Model: "m", Unlisted: true}, {Provider: "p", Model: "m"}},
	}
	order, left := routeSeats(r)
	if len(order) != 2 || order[0].Used == nil || *order[0].Used != 40 || order[0].Account != "p/1" || order[1].Used != nil || order[1].Rest == nil || order[1].Rest.By != "window" || !order[1].Rest.Until.Equal(until) || order[0].Why+order[1].Why != "" {
		t.Errorf("order: %+v", order)
	}
	var why []string
	for _, l := range left {
		why = append(why, l.Why)
	}
	if got, want := strings.Join(why, " "), "no_credits usage_unread budget spend_cap spend_unread spend_unread usage_pace usage_cap model_off not_allowed no_stand_in context_window not_listed other"; got != want {
		t.Errorf("left out for\n%s, want\n%s", got, want)
	}
}

// A route is found by its id alone while the history keeps its day: ids go
// up over time, so they say which day to read. One written the day after it
// began, a day in several files and a zipped day are found too; an id older
// than all that is kept, or of no route, is not.
func TestRouteFoundByItsIDAlone(t *testing.T) {
	fresh(t)
	if err := os.MkdirAll(HistoryDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 10, 10, 12, 0, 0, 0, time.Local)
	write := func(day int, suffix string, ids ...int64) string {
		t.Helper()
		var b strings.Builder
		for _, id := range ids {
			line, err := json.Marshal(Route{ID: id, Time: base.AddDate(0, 0, day), Model: "m" + strconv.FormatInt(id, 10), Done: true})
			if err != nil {
				t.Fatal(err)
			}
			b.Write(append(line, '\n'))
		}
		p := filepath.Join(HistoryDir(), base.AddDate(0, 0, day).Format(dayForm)+suffix)
		if err := os.WriteFile(p, []byte(b.String()), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	gzipFile(write(0, ".jsonl", 1000, 1001, 1002))
	write(3, ".jsonl", 2000, 2003)
	write(3, ".2.jsonl", 2004, 2009)
	write(4, ".jsonl", 3000, 2010, 3001) // 2010 began before midnight and ended after a later one
	s := New()
	h := lanGuard(s.Handler())
	for _, id := range []int64{1000, 1002, 2003, 2004, 2009, 2010, 3000, 3001} {
		n := strconv.FormatInt(id, 10)
		r := httptest.NewRequest("GET", "http://127.0.0.1:3425/v1/magpie/route?id="+n, nil)
		r.RemoteAddr = "127.0.0.1:5000"
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 200 || !strings.Contains(w.Body.String(), `"m`+n+`"`) {
			t.Errorf("route %d: %d %s", id, w.Code, w.Body)
		}
	}
	for _, id := range []int64{999, 1003, 2500, 9000} {
		if _, ok := historyRouteIn(id, routeDays(id)); ok {
			t.Errorf("found a route %d nobody made", id)
		}
	}
	// an old id is looked for where it can be, not in every day kept
	if days := routeDays(1001); len(days) != 2 || days[0] != base.Format(dayForm) {
		t.Errorf("1001 is looked for in %v", days)
	}
}
