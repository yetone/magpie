package gateway

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// antigravitySuspended is Google's answer for an Antigravity account it
// suspended, as bestony's agent showed it on Discord (#feedback, 11-06):
// "Error 403, Message: Antigravity: This service has been disabled in this
// account for violation of Terms of Service. Please submit an appeal to
// continue using this product., Status: PERMISSION_DENIED".
const antigravitySuspended = `{"error":{"code":403,"message":"This service has been disabled in this account for violation of Terms of Service. Please submit an appeal to continue using this product.","status":"PERMISSION_DENIED"}}`

// An account Google suspended is out until an appeal lifts it: the request
// goes on to the next account, and the suspended one rests as disabled by
// Google (until the user checks it again or removes it; canlee886 on X,
// 12-05: two hours as restricted had it asked, and refused, again), not
// the minute of an unknown failure that doubled to ten and had it asked
// every ten minutes for good.
func TestAntigravitySuspendedRestsAsDisabled(t *testing.T) {
	t.Cleanup(provider.AntigravityBuiltinForTest()) // the retired built-in route
	var asked []string
	s, askedUsage := antigravityGroupFor(t, []string{"u1@example.com", "u2@example.com"}, "gemini-3.8-flash", func(w http.ResponseWriter, r *http.Request) {
		who := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		asked = append(asked, who)
		if who == "u1@example.com" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusForbidden)
			io.WriteString(w, antigravitySuspended)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, sse(`data: {"response":{"candidates":[{"content":{"role":"model","parts":[{"text":"from u2"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":10,"candidatesTokenCount":3}}}`))
	})
	turn := func(n int) (int, string) {
		body := fmt.Sprintf(`{"model":"antigravity/gemini-3.8-flash","stream":false,"messages":[{"role":"user","content":"hi %d"}]}`, n)
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(body)))
		return rec.Code, rec.Body.String()
	}
	if code, out := turn(1); code != 200 || !strings.Contains(out, "from u2") || !slices.Equal(asked, []string{"u1@example.com", "u2@example.com"}) {
		t.Fatalf("the turn: %d %s, asked %v", code, out, asked)
	}
	r := lastRoute(s)
	if len(r.Tries) != 2 || r.Tries[0].Status != 403 || r.Tries[0].Fail != failRestricted || r.Tries[0].Rest == nil {
		t.Fatalf("the suspended try: %+v", r.Tries)
	}
	rest := r.Tries[0].Rest
	if d := time.Until(rest.Until); rest.By != "disabled" || rest.Vendor != "Google" || rest.Key != "antigravity@u1@example.com" || d < disabledRest-time.Minute || d > disabledRest {
		t.Fatalf("u1 rests %v by %q (%q) under %q, not %v as disabled by Google", d, rest.By, rest.Vendor, rest.Key, disabledRest)
	}
	if *askedUsage != 0 {
		t.Fatalf("the suspended account's usage was asked again %d times", *askedUsage)
	}
	for n := 2; n <= 4; n++ {
		asked = nil
		if code, _ := turn(n); code != 200 || !slices.Equal(asked, []string{"u2@example.com"}) {
			t.Fatalf("turn %d: %d, asked %v", n, code, asked)
		}
	}
	// past the ten minutes an unknown failure rests at most
	if got, ok := restOf("antigravity@u1@example.com"); !ok || got.Why != failRestricted || time.Until(got.Until) <= longestRetry {
		t.Fatalf("u1's rest %+v %v", got, ok)
	}
}

// The last account left, suspended, rests too, and the agent is told
// Google's own words; lifted on the Routing page (an appeal went through),
// it is asked again.
func TestAntigravitySuspendedAloneRests(t *testing.T) {
	t.Cleanup(provider.AntigravityBuiltinForTest()) // the retired built-in route
	n, back := 0, false
	s, _ := antigravityGroupFor(t, []string{"u1@example.com"}, "gemini-3.8-flash", func(w http.ResponseWriter, r *http.Request) {
		n++
		if back {
			w.Header().Set("Content-Type", "text/event-stream")
			io.WriteString(w, sse(`data: {"response":{"candidates":[{"content":{"role":"model","parts":[{"text":"back"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":10,"candidatesTokenCount":1}}}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		io.WriteString(w, antigravitySuspended)
	})
	turn := func() (int, string) {
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"antigravity/gemini-3.8-flash","stream":false,"messages":[{"role":"user","content":"hi"}]}`)))
		return rec.Code, rec.Body.String()
	}
	if code, out := turn(); code != 403 || !strings.Contains(out, "violation of Terms of Service") || n != 1 {
		t.Fatalf("%d after %d: %s", code, n, out)
	}
	if got, has := restOf("antigravity@u1@example.com"); !has || got.Why != failRestricted || got.By != "disabled" || got.Vendor != "Google" {
		t.Fatalf("the last one's rest %+v %v", got, has)
	}
	if !s.Unrest("antigravity@u1@example.com") {
		t.Fatal("rest not lifted")
	}
	back = true
	if code, out := turn(); code != 200 || !strings.Contains(out, "back") {
		t.Fatalf("after the appeal: %d %s", code, out)
	}
}

// Only Google's suspension of a Google sign-in is read so, the built-in's or
// a Google plugin's: another 403 from Antigravity, and the same words from a
// key's relay or another plugin, fail as before.
func TestAntigravitySuspendedIsGooglesAlone(t *testing.T) {
	t.Cleanup(provider.AntigravityBuiltinForTest()) // the retired built-in route
	ag := candidate{p: provider.Provider{ID: "antigravity", Account: &provider.Account{Agent: "antigravity", User: "u"}}}
	gem := candidate{p: provider.Provider{ID: "gemini", Account: &provider.Account{Agent: "gemini", User: "u"}}}
	key := candidate{p: provider.Provider{ID: "relay", Key: "k"}}
	// the community plugins that sign in to Google (plugins#1148), and
	// another plugin, whose same words are its own
	agPlugin := candidate{p: provider.PluginForTest("antigravity", "antigravity")}
	agy := candidate{p: provider.PluginForTest("agy-cli", "agy-cli")}
	tui := candidate{p: provider.PluginForTest("agy-tui", "agy-tui")}
	// agy-tui's refusal, byte for byte (its refused(ACCOUNT_DISABLED_REFUSED))
	tuiSaid := `{"type":"error","error":{"type":"permission_error","message":"agy-tui: Google has disabled this account's access to Antigravity for violating the Terms of Service (HTTP 403: \"This service has been disabled in this account for violation of Terms of Service\"). Submit an appeal with Google before using this account again."}}`
	other := candidate{p: provider.PluginForTest("kiro", "kiro")}
	said := "Antigravity: This service has been disabled in this account for violation of Terms of Service. Please submit an appeal to continue using this product."
	for _, c := range []struct {
		c      candidate
		status int
		body   string
		want   string
	}{
		{ag, 403, antigravitySuspended, failRestricted},
		{ag, 403, said, failRestricted},
		{gem, 403, antigravitySuspended, failRestricted},
		{ag, 403, `{"error":{"code":403,"message":"The caller does not have permission","status":"PERMISSION_DENIED"}}`, failOther},
		{ag, 400, antigravitySuspended, failOther},
		{key, 403, antigravitySuspended, failOther},
		{agPlugin, 403, antigravitySuspended, failRestricted},
		{agy, 403, said, failRestricted},
		{tui, 403, tuiSaid, failRestricted},
		{agPlugin, 403, `{"error":{"code":403,"message":"The caller does not have permission","status":"PERMISSION_DENIED"}}`, failOther},
		{agPlugin, 400, antigravitySuspended, failOther},
		{other, 403, antigravitySuspended, failOther},
	} {
		if got := failureOf(&c.c, c.status, []byte(c.body)); got != c.want {
			t.Errorf("%s %d %s: %s, want %s", c.c.p.ID, c.status, c.body, got, c.want)
		}
	}
}

// An account Google disabled stays out over a restart of magpie, its row
// still saying who disabled it (canlee886 on X, 12-05: nothing marked the
// banned account, and a two-hour rest that a restart forgot had it asked
// again and again). Checked again (Unrest), it is asked at once, and a
// restart doesn't bring the rest back. Another vendor's restriction is
// not kept: it ends with its two hours, and a restart forgets it.
func TestAntigravityDisabledOutlivesRestart(t *testing.T) {
	t.Cleanup(provider.AntigravityBuiltinForTest()) // the retired built-in route
	var asked []string
	s, _ := antigravityGroupFor(t, []string{"u1@example.com", "u2@example.com"}, "gemini-3.8-flash", func(w http.ResponseWriter, r *http.Request) {
		who := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		asked = append(asked, who)
		if who == "u1@example.com" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusForbidden)
			io.WriteString(w, antigravitySuspended)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, sse(`data: {"response":{"candidates":[{"content":{"role":"model","parts":[{"text":"from u2"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":10,"candidatesTokenCount":3}}}`))
	})
	turn := func() int {
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"antigravity/gemini-3.8-flash","stream":false,"messages":[{"role":"user","content":"hi"}]}`)))
		return rec.Code
	}
	const key = "antigravity@u1@example.com"
	if code := turn(); code != 200 {
		t.Fatalf("the turn: %d, asked %v", code, asked)
	}
	first, ok := restOf(key)
	if !ok || first.By != "disabled" {
		t.Fatalf("u1's rest %+v %v", first, ok)
	}
	// another vendor's restriction beside it, not kept
	restingUntil.Lock()
	other := Rest{Why: failRestricted, By: "restricted", Key: "workbuddy-ai@w@example.com", Until: time.Now().Add(restrictedRest)}
	restingUntil.m[other.Key], restingUntil.note[other.Key] = other.Until, other
	restingUntil.Unlock()
	saveRests()

	restartRests()
	got, ok := restOf(key)
	if !ok || got.Why != failRestricted || got.By != "disabled" || got.Vendor != "Google" || !got.Until.Equal(first.Until) {
		t.Fatalf("after a restart u1 rests %+v %v, want %+v", got, ok, first)
	}
	if rs := RestsUnder("antigravity@"); len(rs) != 1 || rs[0].Key != key || rs[0].Vendor != "Google" {
		t.Fatalf("the providers page reads %+v", rs)
	}
	if _, ok := restOf(other.Key); ok {
		t.Fatal("another vendor's restriction was kept over a restart")
	}
	asked = nil
	if code := turn(); code != 200 || !slices.Equal(asked, []string{"u2@example.com"}) {
		t.Fatalf("after a restart: %d, asked %v", code, asked)
	}

	// Check again: asked at once, and a restart doesn't put it back
	if !s.Unrest(key) {
		t.Fatal("u1's rest not lifted")
	}
	restartRests()
	if _, ok := restOf(key); ok {
		t.Fatal("Check again's lift came back after a restart")
	}
	asked = nil
	if code := turn(); code != 200 || !slices.Equal(asked, []string{"u1@example.com", "u2@example.com"}) {
		t.Fatalf("after Check again: %d, asked %v", code, asked)
	}
}
