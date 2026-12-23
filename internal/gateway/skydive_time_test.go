package gateway

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/settings"
)

// skydiveKeyed is a session on a gateway key.
func skydiveKeyed(s *Server, offer, secret string) *httptest.ResponseRecorder {
	return skydivePost(s, offer, func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+secret) })
}

// skydiveLooked is skydiveServer, whose sessions are looked at all the time.
func skydiveLooked(t *testing.T) *Server {
	t.Helper()
	was := skydiveLook
	skydiveLook = 10 * time.Millisecond
	t.Cleanup(func() { skydiveLook = was })
	return skydiveServer(t)
}

func skydiveChange(t *testing.T, action string, c access.Change) {
	t.Helper()
	if _, err := access.Update(action, c); err != nil {
		t.Fatal(err)
	}
}

// A key with a limit opens sessions once it is given minutes for them, and
// has them for no longer: one that goes on is ended, its client told why
// first, and another isn't opened, nor ChatGPT asked.
func TestSkydiveMinutesUsedUp(t *testing.T) {
	s := skydiveLooked(t)
	far, seen := skydiveChatGPT(t, nil)
	keys, secrets := newCaller(t, "Team")
	id := keys[0].ID
	skydiveChange(t, "limit-key", access.Change{Key: id, Limit: &access.Limit{Tokens: 1 << 40, Period: "day"}})
	_, offer := skydiveOffered(t, "")
	if w := skydiveKeyed(s, offer, secrets[0]); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "Skydive minutes") {
		t.Fatalf("a limit and no minutes: %d %s", w.Code, w.Body)
	}
	skydiveChange(t, "skydive-key", access.Change{Key: id, SkydiveMinutes: 30})
	client, offer := skydiveOffered(t, "")
	skydiveJoin(t, client, far, skydiveKeyed(s, offer, secrets[0]))
	client.send(t, `{"type":"input.text.append","text":"hi"}`)
	if got := far.hears(t); !strings.Contains(got, `"hi"`) {
		t.Fatalf("ChatGPT was told %s", got)
	}

	who, _ := access.Authenticate(secrets[0])
	// as another session of it has; the rest it uses up itself
	access.SkydiveSpend(who, 30*time.Minute-300*time.Millisecond, false)
	got := client.hears(t)
	if gjson.Get(got, "type").Str != "error" || gjson.Get(got, "error.code").Str != "rate_limit_exceeded" || !strings.Contains(gjson.Get(got, "error.message").Str, `"Team" has used its 30 minutes of Skydive for today`) {
		t.Errorf("the client was told %s", got)
	}
	skydiveTold(t, s, s.Recent()[0].Route, "magpie ended it: ")

	_, offer = skydiveOffered(t, "")
	w := skydiveKeyed(s, offer, secrets[0])
	if n, err := strconv.Atoi(w.Header().Get("Retry-After")); w.Code != http.StatusTooManyRequests || err != nil || n < 1 || n > 25*3600 || !strings.Contains(w.Body.String(), "has used its 30 minutes") {
		t.Errorf("%d, again in %q: %s", w.Code, w.Header().Get("Retry-After"), w.Body)
	}
	if n := len(seen()); n != 1 {
		t.Errorf("ChatGPT was asked %d times", n)
	}

	r := httptest.NewRequest("GET", "/v1/magpie/limit", nil)
	r.Header.Set("Authorization", "Bearer "+secrets[0])
	w = httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	if v := gjson.Get(w.Body.String(), "skydive"); v.Get("minutes").Int() != 30 || v.Get("usedSeconds").Int() < 1800 {
		t.Errorf("its limit says %s", w.Body)
	}
}

// How long a session went on is counted for a key with no minutes too, and
// is written down when it ends.
func TestSkydiveIsCounted(t *testing.T) {
	s := skydiveLooked(t)
	far, _ := skydiveChatGPT(t, nil)
	keys, secrets := newCaller(t, "Open")
	client, offer := skydiveOffered(t, "")
	start := time.Now()
	skydiveJoin(t, client, far, skydiveKeyed(s, offer, secrets[0]))
	time.Sleep(50 * time.Millisecond)
	s.skydives.end()
	most := time.Since(start)
	used, err := access.SkydiveUsed(keys[0].ID)
	if err != nil || used < 50*time.Millisecond || used > most {
		t.Errorf("%v used (%v) of the %v it can have gone on", used, err, most)
	}
	b, _ := os.ReadFile(filepath.Join(settings.Dir(), "skydive-time.json"))
	if got := gjson.GetBytes(b, "seconds."+keys[0].ID).Float(); got < .05 {
		t.Errorf("written down: %s", b)
	}
}

// A session whose client never came isn't.
func TestSkydiveNobodyIsNotCounted(t *testing.T) {
	s := skydiveLooked(t)
	skydiveChatGPT(t, nil)
	keys, secrets := newCaller(t, "Open")
	_, offer := skydiveOffered(t, "")
	if w := skydiveKeyed(s, offer, secrets[0]); w.Code != http.StatusCreated {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	time.Sleep(100 * time.Millisecond) // looked at a few times
	s.skydives.end()
	if used, err := access.SkydiveUsed(keys[0].ID); err != nil || used != 0 {
		t.Errorf("%v used (%v)", used, err)
	}
}

// A key's sessions are held to what it is set to while they go on.
func TestSkydiveKeySetMeanwhile(t *testing.T) {
	for what, c := range map[string]struct {
		action string
		change access.Change
		why    string
	}{
		"a limit": {"limit-key", access.Change{Limit: &access.Limit{Tokens: 1 << 40, Period: "day"}}, "can't count"},
		"removed": {"remove-key", access.Change{}, "may no longer be used"},
	} {
		t.Run(what, func(t *testing.T) {
			s := skydiveLooked(t)
			far, _ := skydiveChatGPT(t, nil)
			keys, secrets := newCaller(t, "Team")
			client, offer := skydiveOffered(t, "")
			skydiveJoin(t, client, far, skydiveKeyed(s, offer, secrets[0]))
			c.change.Key = keys[0].ID
			skydiveChange(t, c.action, c.change)
			if got := client.hears(t); gjson.Get(got, "error.code").Str != "session_ended" || !strings.Contains(gjson.Get(got, "error.message").Str, c.why) {
				t.Errorf("the client was told %s", got)
			}
		})
	}
}

// A key with minutes has no session magpie can't end: not one carried
// sealed, nor one while what it has used can't be told.
func TestSkydiveMinutesNeedCounting(t *testing.T) {
	s := skydiveLooked(t)
	seen := skydiveUp(t, nil)
	keys, secrets := newCaller(t, "Team", "Open")
	skydiveChange(t, "skydive-key", access.Change{Key: keys[0].ID, SkydiveMinutes: 30})
	_, offer := skydiveOffered(t, "")
	tunnel := func(secret string) *httptest.ResponseRecorder {
		return skydivePost(s, offer, func(r *http.Request) {
			r.Header.Set("Authorization", "Bearer "+secret)
			r.Header.Set("X-Forwarded-For", "203.0.113.5")
		})
	}
	if w := tunnel(secrets[0]); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "can't count this session's") || !strings.Contains(w.Body.String(), "a tunnel") {
		t.Errorf("through a tunnel: %d %s", w.Code, w.Body)
	}
	if n := len(seen()); n != 0 {
		t.Fatalf("ChatGPT was asked %d times", n)
	}
	if w := tunnel(secrets[1]); w.Code != http.StatusCreated {
		t.Errorf("a key without minutes: %d %s", w.Code, w.Body)
	}

	path := filepath.Join(settings.Dir(), "skydive-time.json")
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, time.Time{}, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if w := skydiveKeyed(s, offer, secrets[0]); w.Code != http.StatusServiceUnavailable || !strings.Contains(w.Body.String(), "can't read how long") {
		t.Errorf("while its time can't be read: %d %s", w.Code, w.Body)
	}
	if n := len(seen()); n != 1 {
		t.Errorf("ChatGPT was asked %d times", n)
	}
}

// A session carried sealed ends once its key is given minutes: nothing
// counts it there. Another key's goes on.
func TestSkydiveSealedEndsOnceHeld(t *testing.T) {
	s, open := skydiveCarrier(t)
	keys, secrets := newCaller(t, "Team", "Open")
	open(secrets[0])
	open(secrets[1])
	skydiveEnds(t, s, 2)
	skydiveChange(t, "skydive-key", access.Change{Key: keys[0].ID, SkydiveMinutes: 30})
	skydiveEnds(t, s, 1)
}
