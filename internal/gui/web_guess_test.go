package gui

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/gateway"
)

var webGuessers int // addresses TestWebKeyGuessesAreHeld has used

// A MAGPIE_WEB_KEY somebody made up isn't found by trying: once too many
// wrong keys came from an address, the right one gets the same answer from
// there, by the link, the form, the cookie, and a tab opening an artifact.
func TestWebKeyGuessesAreHeld(t *testing.T) {
	const key = "correct-horse-battery"
	served := http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) { rw.WriteHeader(http.StatusTeapot) })
	h := webGuard("c", key, "", nil, served)
	signedIn := webSignedIn("c", key, nil)
	// an address of its own each time, as the tries outlive a test
	from := func() string {
		webGuessers++
		return fmt.Sprintf("10.77.%d.%d:5000", webGuessers/256, webGuessers%256)
	}
	link := func(from, k string) *http.Request {
		r := httptest.NewRequest("GET", "/?k="+k, nil)
		r.RemoteAddr = from
		return r
	}
	form := func(from, k string) *http.Request {
		r := httptest.NewRequest("POST", webSignInPath, strings.NewReader(url.Values{"key": {k}}.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.RemoteAddr = from
		return r
	}
	cookies := func(from string, ks ...string) *http.Request {
		r := httptest.NewRequest("GET", "/api/state", nil)
		for _, k := range ks {
			r.AddCookie(&http.Cookie{Name: "c", Value: k})
		}
		r.RemoteAddr = from
		return r
	}
	cookie := func(from, k string) *http.Request { return cookies(from, k) }
	do := func(r *http.Request) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	for name, ask := range map[string]func(from, k string) *http.Request{"link": link, "form": form, "cookie": cookie} {
		guesser, other := from(), from()
		if w := do(ask(other, key)); w.Code == http.StatusUnauthorized {
			t.Fatalf("%s: the key: %d %s", name, w.Code, w.Body)
		}
		for i := range 30 {
			do(ask(guesser, fmt.Sprintf("wrong-key-number-%d", i)))
		}
		right, wrong := do(ask(guesser, key)), do(ask(guesser, "wrong-key-the-last"))
		if right.Code != http.StatusUnauthorized || right.Body.String() != wrong.Body.String() || right.Header().Get("Retry-After") == "" ||
			right.Header().Get("Retry-After") != wrong.Header().Get("Retry-After") || right.Header().Get("Set-Cookie") != "" {
			t.Errorf("%s: the right key after 30 wrong ones: %d %v %s\na wrong one: %d %v", name, right.Code, right.Header(), right.Body, wrong.Code, wrong.Header())
		}
		if signedIn(cookie(guesser, key)) {
			t.Errorf("%s: a tab opening an artifact tells the right key", name)
		}
		if w := do(ask(other, key)); w.Code == http.StatusUnauthorized {
			t.Errorf("%s: another address is held: %d %s", name, w.Code, w.Body)
		}
	}

	// that tab's own tries count
	guesser := from()
	for i := range 30 {
		signedIn(cookie(guesser, fmt.Sprintf("wrong-key-number-%d", i)))
	}
	if signedIn(cookie(guesser, key)) {
		t.Error("wrong keys of a tab opening an artifact aren't counted")
	}
	// and a request holds only a few
	many := make([]string, 500, 501)
	for i := range many {
		many[i] = fmt.Sprintf("wrong-key-number-%d", i)
	}
	if w := do(cookies(from(), append(many, key)...)); w.Code != http.StatusUnauthorized {
		t.Errorf("500 keys tried in one request: %d", w.Code)
	}

	// a browser signed in before goes on, whichever way it signed in, and
	// one left with an old cookie keeps nobody out
	shared := from()
	do(form(shared, key))
	passkey := cookie(shared, key)
	passkey.Header.Set("User-Agent", "a phone with a passkey")
	gateway.PageKeyIn(passkey, key)
	for range 60 {
		do(cookie(shared, "the-key-it-had-before"))
	}
	late := cookie(shared, key)
	late.Header.Set("User-Agent", "one that signs in late")
	if w := do(late); w.Code != http.StatusTeapot {
		t.Errorf("beside a browser with an old cookie: %d %s", w.Code, w.Body)
	}
	for i := range 30 {
		do(form(shared, fmt.Sprintf("wrong-key-number-%d", i)))
	}
	if w := do(cookie(shared, key)); w.Code != http.StatusTeapot {
		t.Errorf("the browser signed in before: %d %s", w.Code, w.Body)
	}
	if w := do(passkey); w.Code != http.StatusTeapot {
		t.Errorf("the one signed in with a passkey: %d %s", w.Code, w.Body)
	}

	// nor from a long key, which trying doesn't find
	const long = "0123456789abcdef0123456789abcdef"
	longGuard, at := webGuard("c", long, "", nil, served), from()
	for i := range 30 {
		longGuard.ServeHTTP(httptest.NewRecorder(), cookie(at, fmt.Sprintf("wrong-key-number-%d", i)))
	}
	w := httptest.NewRecorder()
	longGuard.ServeHTTP(w, cookie(at, long))
	if w.Code != http.StatusTeapot {
		t.Errorf("a long key is held: %d %s", w.Code, w.Body)
	}

	// a key made for one run is random: nobody is kept from it
	webRunKeys.Store(key, true)
	defer webRunKeys.Delete(key)
	if w := do(cookie(guesser, key)); w.Code != http.StatusTeapot {
		t.Errorf("a run's own key is held: %d %s", w.Code, w.Body)
	}
}
