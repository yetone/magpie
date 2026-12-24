package gateway

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/settings"
)

func setKeyHere(t *testing.T, on bool) {
	t.Helper()
	if on && LocalKey() == "" {
		t.Fatal("no local key made")
	}
	if err := settings.SetLocalKey(on); err != nil {
		t.Fatal(err)
	}
	if KeyHere() != on {
		t.Fatalf("KeyHere %v, set %v", KeyHere(), on)
	}
}

// mrchi110108 on X: the gateway on loopback answered any token, so any
// program on this computer (another account, a container on the host's
// network) could spend the user's subscriptions. Settings → Network and
// sharing → Advanced → Require a key on this computer asks a key of this
// computer's callers too, on every route that spends or tells: a model
// call in each protocol, count_tokens, the model list, the quotas, the MCP
// hub and a plugin's tools. The local key passes, in a header, x-api-key,
// ?key= or the path, and reaches the handler as the token it stands for,
// as does an enabled gateway key; what needs no key from another
// computer, and which magpie answers, need none here either. Off (the
// default), a call on loopback is answered on any token, as before.
func TestKeyHereAskedOnEveryRoute(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	t.Setenv("MAGPIE_TRUST_PROXY", "")
	t.Setenv("MAGPIE_PUBLIC_URL", "")
	reached := ""
	h := lanGuard(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached = r.URL.Path + "|" + access.Caller(r.Context()).KeyID + "|" + r.Header.Get("Authorization") + "|" + r.Header.Get("x-api-key") + "|" + r.URL.Query().Get("key")
	}))
	call := func(peer, method, path string, hdr ...string) (int, string) {
		reached = ""
		r := httptest.NewRequest(method, path, nil)
		r.RemoteAddr = peer
		for i := 0; i+1 < len(hdr); i += 2 {
			r.Header.Set(hdr[i], hdr[i+1])
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	const here, v6, lanPeer = "127.0.0.1:51234", "[::1]:51234", "192.168.1.20:51234"
	routes := []struct{ method, path string }{
		{"POST", "/v1/messages"},
		{"POST", "/v1/messages/count_tokens"},
		{"POST", "/v1/chat/completions"},
		{"POST", "/v1/responses"},
		{"POST", "/v1beta/models/gemini-3-pro:generateContent"},
		{"POST", "/api/chat"},
		{"GET", "/v1/models"},
		{"GET", "/api/tags"},
		{"GET", "/v1/magpie/quotas"},
		{"GET", "/v1/magpie/usage"},
		{"POST", HubMCPPath + "claude"},
		{"POST", HubMCPAll},
		{"POST", ToolsMCPPath},
		{"POST", ToolsMCPOne + "fingerprint"},
		{"POST", "/mcp/github"},
		{"POST", CodexPath + "/responses"},
		{"GET", GoroutinesPath},
		{"POST", visitorRunPath + "tok/v1/messages"},
		{"POST", visitorRunPath + "tok/mcp"},
	}

	// off, the default: no key is made, and any token is let in
	if KeyHere() || LocalKeyMade() != "" {
		t.Fatalf("on by default: KeyHere %v, key made %q", KeyHere(), LocalKeyMade())
	}
	for _, rt := range routes {
		if c, body := call(here, rt.method, rt.path); c != 200 || !strings.HasPrefix(reached, rt.path+"|") {
			t.Fatalf("off, %s %s with no key: %d %q reached=%q", rt.method, rt.path, c, body, reached)
		}
	}

	id, secret := tunnelKey(t, "Mine")
	setKeyHere(t, true)
	k := LocalKey()
	other := "local-" + strings.Repeat("0", 48)
	for _, peer := range []string{here, v6} {
		for _, rt := range routes {
			for _, bad := range [][]string{nil, {"Authorization", "Bearer magpie"}, {"Authorization", "Bearer magpie-claude"},
				{"x-api-key", "anything"}, {"Authorization", "Bearer " + other}, {"Authorization", "Bearer " + k + "x"},
				{"Authorization", "Bearer sk-magpie-" + strings.Repeat("0", 32)}} {
				c, body := call(peer, rt.method, rt.path, bad...)
				if c != http.StatusUnauthorized || reached != "" {
					t.Fatalf("on, %s %s %s with %v: %d %q reached=%q", peer, rt.method, rt.path, bad, c, body, reached)
				}
				if len(bad) == 0 && !strings.Contains(body, "Require a key on this computer") {
					t.Fatalf("on, %s %s with no key isn't told where the setting is: %q", rt.method, rt.path, body)
				}
			}
			for _, c := range []struct {
				hdr  []string
				want string
			}{
				{[]string{"Authorization", "Bearer " + k}, "||Bearer magpie||"},
				{[]string{"Authorization", "Bearer " + k + "-claude"}, "||Bearer magpie-claude||"},
				{[]string{"x-api-key", k}, "|||magpie|"},
				{[]string{"x-api-key", k + "-cline"}, "|||magpie-cline|"},
			} {
				if code, body := call(peer, rt.method, rt.path, c.hdr...); code != 200 || reached != rt.path+c.want {
					t.Fatalf("on, %s %s %s with %v: %d %q reached=%q", peer, rt.method, rt.path, c.hdr, code, body, reached)
				}
			}
			q := "?key=" + k
			if strings.Contains(rt.path, "?") {
				q = "&key=" + k
			}
			if code, _ := call(peer, rt.method, rt.path+q); code != 200 || reached != rt.path+"||||magpie" {
				t.Fatalf("on, %s %s %s with ?key=: %d reached=%q", peer, rt.method, rt.path, code, reached)
			}
			// in the path, as Codex beside its ChatGPT sign-in is given it:
			// its own bearer goes on as it came
			if code, _ := call(peer, rt.method, "/"+k+rt.path, "Authorization", "Bearer chatgpt-token"); code != 200 || reached != rt.path+"||Bearer chatgpt-token||" {
				t.Fatalf("on, %s %s %s with the key in the path: %d reached=%q", peer, rt.method, rt.path, code, reached)
			}
			// another local key in the path isn't this one, and is no route
			if code, _ := call(peer, rt.method, "/"+other+rt.path); code != http.StatusUnauthorized || reached != "" {
				t.Fatalf("on, %s %s with another local key in the path: %d reached=%q", peer, rt.path, code, reached)
			}
			// an enabled gateway key
			if code, _ := call(peer, rt.method, rt.path, "Authorization", "Bearer "+secret); code != 200 || !strings.HasPrefix(reached, rt.path+"|"+id+"|") {
				t.Fatalf("on, %s %s %s with a gateway key: %d reached=%q", peer, rt.method, rt.path, code, reached)
			}
		}
	}
	// what any magpie asks before it takes the port, and what needs no key
	// from another computer either
	for _, rt := range []struct{ method, path string }{{"GET", "/"}, {"GET", "/v1"}, {"HEAD", "/"}, {"GET", KeyPagePath}, {"GET", CAPath}} {
		if c, body := call(here, rt.method, rt.path); c != 200 || !strings.HasPrefix(reached, rt.path+"|") {
			t.Errorf("on, %s %s with no key: %d %q", rt.method, rt.path, c, body)
		}
	}
	// a key is still never enough from the LAN while magpie isn't shared
	for _, auth := range [][]string{nil, {"Authorization", "Bearer " + k}, {"Authorization", "Bearer " + secret}} {
		if c, body := call(lanPeer, "POST", "/v1/messages", auth...); c != http.StatusForbidden || reached != "" {
			t.Errorf("a LAN peer with %v: %d %q", auth, c, body)
		}
	}

	// off again: any token, and the local key still works as one
	setKeyHere(t, false)
	for _, auth := range [][]string{nil, {"Authorization", "Bearer anything"}, {"Authorization", "Bearer " + k}} {
		if c, _ := call(here, "POST", "/v1/messages", auth...); c != 200 || reached == "" {
			t.Errorf("off again, with %v: %d", auth, c)
		}
	}
}

// A settings file that can't be read while a key was made is unknown: the
// key is asked, so a computer that turned it on isn't opened by a broken
// file; one that never made a key keeps working.
func TestKeyHereUnreadSettings(t *testing.T) {
	fresh(t)
	if err := os.MkdirAll(settings.Dir(), 0o700); err != nil {
		t.Fatal(err)
	}
	path := settings.Path()
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if KeyHere() {
		t.Fatal("no key ever made, yet one is asked")
	}
	if LocalKey() == "" {
		t.Fatal("no key made")
	}
	if !KeyHere() {
		t.Fatal("a key made and settings unread, yet none is asked")
	}
}

// The local key is made once, kept in magpie's folder readable by this user
// only, never takes another key's form, and is told apart from a proxy's
// route; what is shown of an address never holds it.
func TestLocalKeyKept(t *testing.T) {
	fresh(t)
	if LocalKeyMade() != "" {
		t.Fatal("made before asked")
	}
	k := LocalKey()
	if !strings.HasPrefix(k, "local-") || !LocalKeySegment(k) || LocalKey() != k || LocalKeyMade() != k {
		t.Fatalf("key %q", k)
	}
	if st, err := os.Stat(localKeyPath()); err != nil || (os.PathSeparator == '/' && st.Mode().Perm() != 0o600) {
		t.Fatalf("kept as %v %v", st.Mode(), err)
	}
	if access.Named(k) || strings.HasPrefix(k, Token) || strings.HasPrefix(k, "wsl-") {
		t.Fatalf("%q takes another key's form", k)
	}
	for _, seg := range []string{"local-", "local-abc", "local-" + strings.Repeat("g", 48), "route", k + "0"} {
		if LocalKeySegment(seg) {
			t.Errorf("%q read as a local key", seg)
		}
	}
	u := URL() + "/" + k + CodexPath
	if s := HideLocalKey(u); strings.Contains(s, k) || s != URL()+"/local-…"+CodexPath {
		t.Errorf("shown: %s", s)
	}
	if s := WithoutLocalKey(u); s != URL()+CodexPath {
		t.Errorf("without: %s", s)
	}
	if s := HideLocalKey(URL() + "/local-route/v1"); s != URL()+"/local-route/v1" {
		t.Errorf("a route of the user's own shown as %s", s)
	}
	setKeyHere(t, true)
	if OwnKey() != k || OwnKeyFor("cline") != k+"-cline" {
		t.Errorf("own key %q %q", OwnKey(), OwnKeyFor("cline"))
	}
	setKeyHere(t, false)
	if OwnKey() != Token || OwnKeyFor("cline") != TokenFor("cline") {
		t.Errorf("off: own key %q %q", OwnKey(), OwnKeyFor("cline"))
	}
}

// magpie's own requests to the gateway on loopback carry the local key
// while one is asked here (SelfClient), and never to another address; a
// request that names a key of its own keeps it.
func TestSelfTransportSendsTheKeyHereOnly(t *testing.T) {
	fresh(t)
	var got []string
	next := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		got = append(got, r.URL.Host+" "+r.Header.Get("Authorization"))
		return &http.Response{StatusCode: 200, Body: http.NoBody, Request: r}, nil
	})
	rt := SelfTransport(next)
	do := func(u string, hdr ...string) {
		r, _ := http.NewRequest("GET", u, nil)
		for i := 0; i+1 < len(hdr); i += 2 {
			r.Header.Set(hdr[i], hdr[i+1])
		}
		rt.RoundTrip(r)
	}
	do("http://127.0.0.1:3425/v1/models")
	setKeyHere(t, true)
	k := LocalKey()
	do("http://127.0.0.1:3425/v1/models")
	do("http://localhost:3425/v1/models")
	do("http://[::1]:3425/v1/models")
	do("http://192.168.1.20:3425/v1/models")
	do("https://example.com/v1/models")
	do("http://127.0.0.1:3425/v1/models", "Authorization", "Bearer sk-magpie-mine")
	do("http://127.0.0.1:3425/v1/models", "x-api-key", "mine")
	want := []string{
		"127.0.0.1:3425 ",
		"127.0.0.1:3425 Bearer " + k,
		"localhost:3425 Bearer " + k,
		"[::1]:3425 Bearer " + k,
		"192.168.1.20:3425 ",
		"example.com ",
		"127.0.0.1:3425 Bearer sk-magpie-mine",
		"127.0.0.1:3425 ",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("sent:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// The goroutine dump answered ahead of everything (dumpFirst) is asked the
// local key once one was made, so it isn't a way round the key; with none
// made it is answered as before.
func TestDumpFirstAsksTheKeyHere(t *testing.T) {
	fresh(t)
	req := func(hdr ...string) *http.Request {
		r := httptest.NewRequest("GET", GoroutinesPath, nil)
		r.RemoteAddr = "127.0.0.1:5555"
		for i := 0; i+1 < len(hdr); i += 2 {
			r.Header.Set(hdr[i], hdr[i+1])
		}
		return r
	}
	if !dumpKeyed(req()) {
		t.Fatal("no key made, yet the dump is held back")
	}
	k := LocalKey()
	if dumpKeyed(req()) || dumpKeyed(req("Authorization", "Bearer magpie")) {
		t.Fatal("a key made, and the dump goes ahead of lanGuard without it")
	}
	if !dumpKeyed(req("Authorization", "Bearer "+k)) || !dumpKeyed(req("x-api-key", k)) {
		t.Fatal("the dump with the key held back")
	}
}

// Codex beside its ChatGPT sign-in, given the local key in its address,
// keeps working while magpie is quit: the relay takes the key off its path
// and passes the turn on with Codex's own sign-in alone.
func TestCodexRelayTakesTheLocalKeyOff(t *testing.T) {
	fresh(t)
	up := newRelayUp(t)
	k := LocalKey()
	rec := relayDo(CodexRelay(), "POST", "127.0.0.1:3425", "/"+k+CodexPath+"/responses", `{"model":"gpt-5.5","input":"hi","stream":true}`,
		map[string]string{"Authorization": "Bearer chatgpt-token", "Content-Type": "application/json"})
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	got := up.sent()
	if len(got) != 1 || got[0].path != "/backend-api/codex/responses" || got[0].auth != "Bearer chatgpt-token" || strings.Contains(got[0].path+got[0].body, k) {
		t.Fatalf("upstream was sent %+v", got)
	}
}

// OwnURL is this gateway's port on loopback alone: a server elsewhere on
// this computer, or on another, is never handed the local key.
func TestOwnURLIsTheGatewayOnLoopbackAlone(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "127.0.0.1:3591")
	for u, want := range map[string]bool{
		"http://127.0.0.1:3591/mcp/tools/x": true,
		"http://localhost:3591/mcp":         true,
		"http://[::1]:3591/":                true,
		"http://127.0.0.1:3592/mcp":         false,
		"http://localhost/mcp":              false,
		"http://192.168.1.20:3591/mcp":      false,
		"https://example.com:3591/mcp":      false,
		"ftp://127.0.0.1:3591/":             false,
		"::":                                false,
	} {
		if got := OwnURL(u); got != want {
			t.Errorf("OwnURL(%s) = %v, want %v", u, got, want)
		}
	}
}
