package gateway

import (
	"fmt"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// refreshAsker presses the refresh of card id, of user, as another machine
// holding a plain gateway key does, and gives the status and the reply.
func refreshAsker(t *testing.T) func(id, user string) (int, string) {
	t.Helper()
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	_, secrets := newCaller(t, "Owner")
	h := lanGuard(New().Handler())
	return func(id, user string) (int, string) {
		t.Helper()
		q := url.Values{"provider": {id}, "user": {user}}
		r := httptest.NewRequest("POST", provider.RemoteRefreshPath+"?"+q.Encode(), nil)
		r.RemoteAddr = "192.168.1.9:5000"
		r.Header.Set("Authorization", "Bearer "+secrets[0])
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
}

// refreshesKept is how many cards are remembered as read again, and the
// bytes of their names.
func refreshesKept() (n, size int) {
	remoteRefreshes.Lock()
	defer remoteRefreshes.Unlock()
	for k := range remoteRefreshes.at {
		size += len(k)
	}
	return len(remoteRefreshes.at), size
}

// The card another magpie asks to be read again is named by the caller, and
// was remembered whole for as long as magpie ran, there being such a card or
// not: a gateway key was enough to have up to a megabyte more kept by every
// request.
func TestRemoteRefreshNamesBounded(t *testing.T) {
	ask := refreshAsker(t)

	long := strings.Repeat("a", 513)
	for _, c := range []struct{ name, id, user string }{
		{"a long provider", long, ""},
		{"a long account", "codex", long},
		{"a remote's long card", "m1/" + long, "a@x.com"},
	} {
		code, body := ask(c.id, c.user)
		if code != 400 || strings.Contains(body, long) {
			t.Errorf("%s: %d, %d bytes said back", c.name, code, len(body))
		}
		if n, size := refreshesKept(); n != 0 {
			t.Errorf("%s is remembered: %d of %d bytes", c.name, n, size)
		}
	}
	// the longest there may be is a card like any other
	if code, body := ask("codex", long[:512]); code != 200 {
		t.Errorf("an account of 512 bytes: %d %.200s", code, body)
	}

	for i := range 1100 {
		if code, body := ask("codex", fmt.Sprintf("nobody-%d@x.com", i)); code != 200 {
			t.Fatalf("account %d: %d %.200s", i, code, body)
		}
	}
	if n, _ := refreshesKept(); n > 1024 {
		t.Errorf("%d cards are remembered as read again", n)
	}

	// what is older than the gap is let go, and leaves room
	remoteRefreshes.Lock()
	for k := range remoteRefreshes.at {
		remoteRefreshes.at[k] = time.Now().Add(-remoteRefreshGap)
	}
	remoteRefreshes.Unlock()
	ask("codex", "a@x.com")
	if n, _ := refreshesKept(); n != 1 {
		t.Errorf("%d cards are remembered a gap later, want the one just asked", n)
	}
}

// An account is read again by its name in any letter case, so every spelling
// of it counts as that account for the gap between two reads: "ſ" is an "s"
// to strings.EqualFold, and "K" (the kelvin sign) a "k".
func TestRemoteRefreshOneGapEverySpelling(t *testing.T) {
	ask := refreshAsker(t)
	for _, user := range []string{"task@x.com", "TASK@X.COM", "taſk@x.com", "tas\u212a@x.com", "TAſ\u212a@x.com"} {
		if !strings.EqualFold(user, "task@x.com") {
			t.Fatalf("%q is another account", user)
		}
		if code, body := ask("codex", user); code != 200 {
			t.Fatalf("%q: %d %.200s", user, code, body)
		}
	}
	if n, _ := refreshesKept(); n != 1 {
		t.Errorf("one account spelled five ways may be read %d times at once", n)
	}
	ask("codex", "tusk@x.com")
	ask("claude", "task@x.com")
	if n, _ := refreshesKept(); n != 3 {
		t.Errorf("%d cards remembered, want three: another account and another provider are cards of their own", n)
	}
}
