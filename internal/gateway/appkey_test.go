package gateway

import (
	"bytes"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

// appKeyOf is the key made for id, failing when there is none.
func appKeyOf(t *testing.T, id string) string {
	t.Helper()
	k, err := AppKey(id)
	if err != nil || k == "" {
		t.Fatalf("AppKey(%s) = %q, %v", id, k, err)
	}
	return k
}

// infinitaryNamed has the gateway count magpie-infinitary as Infinitary's, and
// know Codex by its address, as the registry does in the app.
func infinitaryNamed(t *testing.T) {
	was := usage.PluginAgents
	usage.PluginAgents = func() []usage.Known {
		return []usage.Known{{ID: "infinitary", Names: []string{"infinitary"}}, {ID: "codex", Names: []string{"codex"}}}
	}
	t.Cleanup(func() { usage.PluginAgents = was })
}

// The key an app is given to paste can't come up in a reply by chance: 48
// random hex digits between local- and the agent's name (#11235, jinpwng on
// X: Infinitary refuses a whole reply with its key anywhere in it, and
// magpie-infinitary was in the path of the folder the agent worked in). It
// is made once and kept readable by this user only, and no other agent's.
func TestAppKeyKept(t *testing.T) {
	fresh(t)
	k := appKeyOf(t, "infinitary")
	seg, ok := strings.CutSuffix(k, "-infinitary")
	if !ok || !LocalKeySegment(seg) {
		t.Fatalf("key %q", k)
	}
	if strings.Contains(k, Token) || access.Named(k) || seg == LocalKey() {
		t.Fatalf("%q takes another key's form, or holds a word a path may have", k)
	}
	if again := appKeyOf(t, "infinitary"); again != k {
		t.Fatalf("made again: %q, was %q", again, k)
	}
	if st, err := os.Stat(appKeyPath("infinitary")); err != nil || (os.PathSeparator == '/' && st.Mode().Perm() != 0o600) {
		t.Fatalf("kept as %v %v", st, err)
	}
	if err := DropAppKey("infinitary"); err != nil {
		t.Fatal(err)
	}
	if next := appKeyOf(t, "infinitary"); next == k {
		t.Fatal("the key ended by a disconnect was given again")
	}
}

// A key file that can't be read, or holds something else, is said and left
// as it is: a new key made over it would end the one pasted in the app with
// no word of why. A file cut short before a key was in it never gave one.
func TestAppKeyUnreadIsNotMadeAgain(t *testing.T) {
	fresh(t)
	path := appKeyPath("infinitary")
	if err := os.MkdirAll(settings.Dir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("something else\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if k, err := AppKey("infinitary"); k != "" || err == nil || !strings.Contains(err.Error(), path) {
		t.Fatalf("AppKey over a file that is no key: %q, %v", k, err)
	}
	if b, _ := os.ReadFile(path); string(b) != "something else\n" {
		t.Fatalf("written over: %q", b)
	}
	// one that can't be opened at all: a folder stands in for it, as root
	// and Windows read past a file's mode
	os.Remove(path)
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	filememo.Forget()
	if k, err := AppKey("infinitary"); k != "" || err == nil {
		t.Fatalf("AppKey over a file that can't be read: %q, %v", k, err)
	}
	if st, err := os.Stat(path); err != nil || !st.IsDir() {
		t.Fatal("written over")
	}
	// the user's Disconnect ends it either way
	if err := DropAppKey("infinitary"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	filememo.Forget()
	appKeyOf(t, "infinitary")
}

// The app's own key reaches exactly as far as the local key does: from this
// computer, in each place a key is read, as the token that names the app,
// while a key is asked here too; never from another computer, shared or
// not, never at another agent's address, and no longer once ended. The
// words given before are answered as any token on loopback is.
func TestAppKeyReachesThisComputerOnly(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	t.Setenv("MAGPIE_TRUST_PROXY", "")
	t.Setenv("MAGPIE_PUBLIC_URL", "")
	infinitaryNamed(t)
	var got *http.Request
	h := lanGuard(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { got = r }))
	call := func(peer, path string, hdr ...string) (int, string) {
		got = nil
		r := httptest.NewRequest("POST", path, nil)
		r.RemoteAddr = peer
		for i := 0; i+1 < len(hdr); i += 2 {
			r.Header.Set(hdr[i], hdr[i+1])
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	const here, lanPeer = "127.0.0.1:51234", "192.168.1.20:51234"
	const own, plain, other = "/agent/infinitary/v1/responses", "/v1/responses", "/agent/codex/v1/responses"
	k := appKeyOf(t, "infinitary")
	passes := func(when, path string) {
		t.Helper()
		for _, c := range []struct {
			name string
			path string
			hdr  []string
			key  func() string
		}{
			{"bearer", path, []string{"Authorization", "Bearer " + k}, func() string { return strings.TrimPrefix(got.Header.Get("Authorization"), "Bearer ") }},
			{"x-api-key", path, []string{"x-api-key", k}, func() string { return got.Header.Get("x-api-key") }},
			{"?key=", path + "?key=" + k, nil, func() string { return got.URL.Query().Get("key") }},
		} {
			code, body := call(here, c.path, c.hdr...)
			if code != 200 || got == nil {
				t.Fatalf("%s, %s as %s: %d %s", when, path, c.name, code, body)
			}
			if v := c.key(); v != "magpie-infinitary" {
				t.Errorf("%s, %s as %s reached the gateway as %q", when, path, c.name, v)
			}
			if a := agentOf(got); a != "infinitary" {
				t.Errorf("%s, %s as %s is counted as %q", when, path, c.name, a)
			}
		}
	}
	refused := func(when, peer, path, key string, want int) {
		t.Helper()
		if code, body := call(peer, path, "Authorization", "Bearer "+key); code != want || got != nil {
			t.Errorf("%s: %d %s, want %d", when, code, body, want)
		}
	}

	passes("no key asked here", own)
	passes("no key asked here", plain)
	for _, old := range []string{"magpie", "magpie-infinitary"} {
		if code, body := call(here, own, "Authorization", "Bearer "+old); code != 200 || agentOf(got) != "infinitary" {
			t.Errorf("the key %s given before: %d %s", old, code, body)
		}
	}
	refused("not shared", lanPeer, own, k, http.StatusForbidden)

	setKeyHere(t, true)
	passes("a key asked here", own)
	passes("a key asked here", plain)
	refused("at another agent's address", here, other, k, http.StatusUnauthorized)
	refused("with an end missing", here, own, k[:len(k)-1], http.StatusUnauthorized)
	refused("named after another agent", here, plain, strings.TrimSuffix(k, "infinitary")+"codex", http.StatusUnauthorized)
	refused("its digits alone", here, plain, strings.TrimSuffix(k, "-infinitary"), http.StatusUnauthorized)
	for _, old := range []string{"magpie", "magpie-infinitary"} {
		if _, body := call(here, own, "Authorization", "Bearer "+old); got != nil || !strings.Contains(body, "Copy key") {
			t.Errorf("%s with a key asked here isn't told where the new one is: %s", old, body)
		}
	}

	st := settings.Load()
	st.LAN = true
	if err := settings.Save(st); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{own, plain} {
		refused("another computer, shared", lanPeer, path, k, http.StatusUnauthorized)
	}

	// ended by the user's Disconnect
	if err := DropAppKey("infinitary"); err != nil {
		t.Fatal(err)
	}
	refused("ended", here, own, k, http.StatusUnauthorized)
	refused("ended", here, plain, k, http.StatusUnauthorized)
}

// A web page on this computer that learned the key is no better off than
// one with the word before: corsGuard asks a gateway key of it.
func TestAppKeyLetsNoWebPageIn(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	k := appKeyOf(t, "infinitary")
	st := settings.Load()
	st.CORSOrigins = []string{"https://app.example.com"}
	if err := settings.Save(st); err != nil {
		t.Fatal(err)
	}
	h := lanGuard(New().Handler())
	for _, origin := range []string{"https://elsewhere.example", "https://app.example.com", "null", "http://x.localhost:8080"} {
		for _, path := range []string{"/agent/infinitary/v1/models", "/v1/models"} {
			r := httptest.NewRequest("GET", "http://127.0.0.1:3425"+path, nil)
			r.RemoteAddr = "127.0.0.1:50000"
			r.Header.Set("Origin", origin)
			r.Header.Set("Authorization", "Bearer "+k)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != http.StatusForbidden && w.Code != http.StatusUnauthorized {
				t.Errorf("a page of %s asking %s: %d %s", origin, path, w.Code, w.Body)
			}
		}
	}
}

// AppKeyOld follows what the app itself last sent: the word it was given
// before, of the two, and none once it sends its own key, or a gateway key
// the user made. A web page, another agent and another computer don't turn
// it.
func TestAppKeyOldFollowsTheApp(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	t.Setenv("MAGPIE_TRUST_PROXY", "")
	infinitaryNamed(t)
	_, secret := tunnelKey(t, "Mine")
	h := lanGuard(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	call := func(peer, path, key string, hdr ...string) {
		r := httptest.NewRequest("POST", "http://127.0.0.1:3425"+path, nil) // at another name a page is refused for it (rebound)
		r.RemoteAddr = peer
		if key != "" {
			r.Header.Set("Authorization", "Bearer "+key)
		}
		for i := 0; i+1 < len(hdr); i += 2 {
			r.Header.Set(hdr[i], hdr[i+1])
		}
		h.ServeHTTP(httptest.NewRecorder(), r)
	}
	const here = "127.0.0.1:51234"
	const own = "/agent/infinitary/v1/responses"
	is := func(want, when string) {
		t.Helper()
		if got := AppKeyOld("infinitary"); got != want {
			t.Fatalf("%s: old %q, want %q", when, got, want)
		}
	}
	k := appKeyOf(t, "infinitary")
	is("", "nothing asked yet")
	call(here, "/agent/codex/v1/responses", "magpie")
	call(here, "/v1/responses", "magpie")
	call(here, own, "magpie", "Origin", "https://elsewhere.example")
	call("192.168.1.20:51234", own, "magpie")
	call(here, own, "")
	is("", "others' requests")
	call(here, own, "magpie-infinitary")
	is("magpie-infinitary", "magpie-infinitary")
	call(here, own, "")
	call(here, own, k, "Origin", "https://elsewhere.example")
	is("magpie-infinitary", "a request that says nothing of the app's key")
	call(here, own, k)
	is("", "its own key")
	call(here, own, "magpie")
	is("magpie", "magpie")
	call(here, own, "magpie-infinitary")
	is("magpie-infinitary", "the other word")
	call(here, own, "magpie")
	is("magpie", "and back")
	call(here, own, secret)
	is("", "a gateway key")
	call(here, "/v1/responses", "magpie-infinitary")
	is("magpie-infinitary", "at the address without its name")
	call(here, "/v1/responses", k)
	is("", "its own key there")
	// refused for it, the row still says so
	setKeyHere(t, true)
	call(here, own, "magpie-infinitary")
	is("magpie-infinitary", "refused while a key is asked here")
	if err := DropAppKey("infinitary"); err != nil {
		t.Fatal(err)
	}
	is("", "disconnected")
	// nothing but the words given before is ever said
	if err := os.WriteFile(appKeyOldPath("infinitary"), []byte(k+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	is("", "another word in the file")
}

// The key is in nothing magpie keeps or prints of a call: the recent call's
// headers, its request, the log, or what goes to the vendor.
func TestAppKeyIsInNoLog(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	infinitaryNamed(t)
	var sent string
	serveOn(t, "fake", "sk-vendor-0123456789", []string{"m1"}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		h, _ := json.Marshal(r.Header)
		sent = string(h) + string(b)
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"id":"c1","model":"m1","choices":[{"index":0,"message":{"role":"assistant","content":"OK"},"finish_reason":"stop"}]}`)
	}))
	var lines bytes.Buffer
	was := log.Writer()
	log.SetOutput(&lines)
	t.Cleanup(func() { log.SetOutput(was) })
	s := New()
	h := lanGuard(s.Handler())
	k := appKeyOf(t, "infinitary")
	post := func(path, key string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "http://127.0.0.1:3425"+path, strings.NewReader(`{"model":"fake/m1","messages":[{"role":"user","content":"hi"}]}`))
		r.RemoteAddr = "127.0.0.1:50000"
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer "+key)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if w := post("/agent/infinitary/v1/chat/completions", k); w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if len(s.Recent()) == 0 {
		t.Fatal("the call wasn't kept")
	}
	c := s.Recent()[0]
	if c.Agent != "infinitary" {
		t.Errorf("counted as %q", c.Agent)
	}
	kept, _ := json.Marshal(c)
	hdrs, _ := json.Marshal(c.Headers())
	// and one refused
	setKeyHere(t, true)
	refusal := post("/agent/codex/v1/chat/completions", k)
	if refusal.Code != http.StatusUnauthorized {
		t.Errorf("at another agent's address: %d", refusal.Code)
	}
	digits := strings.TrimSuffix(strings.TrimPrefix(k, "local-"), "-infinitary")
	for name, s := range map[string]string{"the recent call": string(kept), "its headers": string(hdrs), "the vendor's request": sent, "the log": lines.String(), "the refusal": refusal.Body.String()} {
		if strings.Contains(s, digits) {
			t.Errorf("%s has the key: %s", name, s)
		}
	}
	if sent == "" || c.Headers() == nil {
		t.Error("nothing to look in")
	}
}
