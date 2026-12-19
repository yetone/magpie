package gui

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/gwmw"
	"github.com/yetone/magpie/internal/masking"
	"github.com/yetone/magpie/internal/maskrec"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// TuChuan9527 on X: a gateway shared with other people kept what each of
// their requests said for whoever opens its page, with the switch that
// stops it on by default. In gateway mode request content is off until the
// admin turns it on in Settings › Privacy & Security: no route of the page gives a
// request's text, its reply, the request as masking sent it, the text
// around a masked value or the value itself, and what was kept before
// gateway mode is let go of at the next read. The calls themselves (model,
// status, tokens) are still listed. Turned on there, it is shown as it is
// outside gateway mode; out of gateway mode nothing changes.
func TestGatewayModeKeepsRequestContentFromThePage(t *testing.T) {
	const key = "sk-proj-abcdEFGH1234ijklMNOP5678qrst"
	sandboxHome(t)
	was, wasBox := agentsHere, containerKept
	agentsHere = func() bool { return true }
	containerKept = func() bool { return false }
	t.Cleanup(func() { agentsHere, containerKept = was, wasBox })
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"the secret reply"}}],"usage":{"prompt_tokens":12,"completion_tokens":3}}`)
	}))
	defer up.Close()
	if err := provider.Save(provider.Provider{ID: "routed", Name: "Routed", Chat: up.URL, Key: "fixture"}); err != nil {
		t.Fatal(err)
	}
	if err := settings.Save(settings.Settings{Redact: true}); err != nil {
		t.Fatal(err)
	}
	defer gwmw.Mask(masking.Masker{})()
	maskrec.Clear()
	t.Cleanup(func() { maskrec.Clear() })
	s := gateway.New()
	wasGW := served.Load()
	served.Store(s)
	t.Cleanup(func() { served.Store(wasGW) })
	srv := webPageHandler(t, webHost{func() {}}, nil)

	ask := func(said string) int64 {
		t.Helper()
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"routed/m","messages":[{"role":"user","content":"`+said+` my key is `+key+`"}]}`))
		r.Header.Set("User-Agent", "codex")
		s.Handler().ServeHTTP(w, r)
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "the secret reply") {
			t.Fatalf("gateway: %d %.300s", w.Code, w.Body)
		}
		rs := s.Trace(context.Background(), 0, 0).Routes
		return rs[len(rs)-1].ID
	}
	do := func(method, path, body string) (int, string) {
		t.Helper()
		w := httptest.NewRecorder()
		srv.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
		return w.Code, w.Body.String()
	}
	hidden := func() bool {
		t.Helper()
		_, b := do("GET", "/api/settings", "")
		var st struct {
			RequestTextHidden bool `json:"requestTextHidden"`
		}
		if err := json.Unmarshal([]byte(b), &st); err != nil {
			t.Fatalf("settings: %v %.300s", err, b)
		}
		return st.RequestTextHidden
	}
	// what the page says of route's request, all of it: the call, the
	// context's text and reply, and the masking records with their
	// values and the request as sent
	said := func(route int64) string {
		t.Helper()
		var all strings.Builder
		id := strconv.FormatInt(route, 10)
		for _, path := range []string{"/api/gateway/call?route=" + id, "/api/context/text?id=" + id + "&kind=chat&item=0", "/api/context/reply?id=" + id, "/api/masking/records?limit=50"} {
			_, b := do("GET", path, "")
			all.WriteString(b)
		}
		rs, _ := maskrec.List(0, 50, maskrec.Filter{})
		for _, r := range rs {
			k := strconv.FormatInt(r.Key, 10)
			for _, path := range []string{"/api/masking/record?key=" + k, "/api/masking/sent?key=" + k} {
				_, b := do("GET", path, "")
				all.WriteString(b)
			}
			for _, v := range r.Values {
				_, b := do("GET", "/api/masking/value?p="+url.QueryEscape(v.Placeholder), "")
				all.WriteString(b)
				_, b = do("POST", "/api/masking/values", `{"ps":["`+v.Placeholder+`"]}`)
				all.WriteString(b)
			}
		}
		_, b := do("GET", "/api/masking/records?limit=50&q=abcdEFGH", "")
		all.WriteString(b)
		return all.String()
	}
	shows := func(what string, route int64, want bool) {
		t.Helper()
		got := said(route)
		for _, s := range []string{"secret question", "the secret reply", key} {
			if strings.Contains(got, s) != want {
				t.Errorf("%s: says %q %v, want %v:\n%.2000s", what, s, !want, want, got)
			}
		}
	}

	// out of gateway mode, as before: shown
	before := ask("the first secret question")
	if hidden() {
		t.Fatal("out of gateway mode: request content hidden")
	}
	shows("out of gateway mode", before, true)

	// magpie web's page in gateway mode: none of it, from what was kept
	// before or from a request now, while the call is listed still
	webPage.Store(true)
	if code, b := do("POST", "/api/settings/gateway-mode", `{"mode":"on"}`); code != http.StatusOK {
		t.Fatalf("gateway mode: %d %s", code, b)
	}
	if !hidden() {
		t.Fatal("gateway mode: Show request content reads on")
	}
	shows("gateway mode, kept before", before, false)
	now := ask("the second secret question")
	// kept by masking without its text, before any read lets go of it
	if rs, _ := maskrec.List(0, 50, maskrec.Filter{}); len(rs) != 2 {
		t.Fatalf("gateway mode: %d masking records, want both requests'", len(rs))
	} else if sent, ok := maskrec.SentOf(rs[0].Key); rs[0].Route != now || ok || sent != "" || len(rs[0].Snips) != 0 {
		t.Fatalf("gateway mode: the masking record keeps the text: %+v %q", rs[0], sent)
	}
	shows("gateway mode", now, false)
	// and the page is told why, so it says so and not that magpie
	// restarted, and that this run holds the record, so what its answer
	// put back is known (rigentei on X, in Docker)
	record := func(what string, hidden bool) {
		t.Helper()
		rs, _ := maskrec.List(0, 1, maskrec.Filter{})
		_, b := do("GET", "/api/masking/record?key="+strconv.FormatInt(rs[0].Key, 10), "")
		var r struct{ Held, Hidden bool }
		if err := json.Unmarshal([]byte(b), &r); err != nil || !r.Held || r.Hidden != hidden {
			t.Errorf("%s: record %+v (%v), want held, hidden %v: %.300s", what, r, err, hidden, b)
		}
	}
	record("gateway mode", true)
	var calls []gateway.Call
	for _, c := range s.Recent() {
		if c.Route == now {
			calls = append(calls, c)
		}
	}
	if len(calls) != 1 || calls[0].Model == "" || calls[0].Status != 200 || calls[0].Usage.Input == 0 || calls[0].RequestBody != "" || calls[0].ResponseBody != "" {
		t.Fatalf("gateway mode: the call, without its bodies: %+v", calls)
	}

	// the admin turns it on in Settings › Privacy & Security: shown from then on,
	// and kept on through a save that doesn't send it
	if code, b := do("POST", "/api/settings", `{"hideRequestText":false,"showRequestText":true}`); code != http.StatusOK {
		t.Fatalf("turn on: %d %s", code, b)
	}
	if code, b := do("POST", "/api/settings", `{"theme":"dark"}`); code != http.StatusOK {
		t.Fatalf("save: %d %s", code, b)
	}
	if hidden() {
		t.Fatal("turned on: request content hidden")
	}
	shows("turned on in gateway mode", ask("the third secret question"), true)
	record("turned on in gateway mode", false)

	// and off again
	if code, b := do("POST", "/api/settings", `{"hideRequestText":true,"showRequestText":false}`); code != http.StatusOK {
		t.Fatalf("turn off: %d %s", code, b)
	}
	if !hidden() {
		t.Fatal("turned off: request content shown")
	}
	shows("turned off in gateway mode", ask("the fourth secret question"), false)
}
