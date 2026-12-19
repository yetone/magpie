package gui

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/netproxy"
	"github.com/yetone/magpie/internal/netproxy/sshtest"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

func proxiesRig(t *testing.T) (call func(path, body string) (int, string), state func() settingsJSON) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	os.MkdirAll(filepath.Join(home, ".config"), 0o755)
	h := Handler(nil, nil)
	call = func(path, body string) (int, string) {
		rec := httptest.NewRecorder()
		method := "POST"
		if body == "" {
			method = "GET"
		}
		h.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
		return rec.Code, rec.Body.String()
	}
	state = func() settingsJSON {
		code, body := call("/api/settings", "")
		if code != 200 {
			t.Fatalf("settings %d %s", code, body)
		}
		var s settingsJSON
		if err := json.Unmarshal([]byte(body), &s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	return call, state
}

// A saved proxy is added, edited (a blank password keeps the saved one),
// chosen by Settings and a provider, and refused deletion while chosen. The
// page is never sent the password, in a save's answer or in the state.
func TestSavedProxiesAPI(t *testing.T) {
	call, state := proxiesRig(t)
	const pass = "hunter2:/@secret"
	code, body := call("/api/proxies/save", `{"name":"Office","url":"127.0.0.1:7890","user":"me","pass":"`+pass+`"}`)
	if code != 200 || strings.Contains(body, "hunter2") {
		t.Fatalf("save: %d %s", code, body)
	}
	s := state()
	if len(s.SavedProxies) != 1 {
		t.Fatalf("state: %+v", s.SavedProxies)
	}
	px := s.SavedProxies[0]
	if px.Name != "Office" || px.URL != "127.0.0.1:7890" || px.User != "me" || !px.HasPass || !strings.HasPrefix(px.ID, "px") {
		t.Fatalf("saved: %+v", px)
	}
	if _, raw := call("/api/settings", ""); strings.Contains(raw, "hunter2") || strings.Contains(raw, "secret") {
		t.Fatalf("the password is in the state: %s", raw)
	}
	// an edit with no password sent keeps it
	if code, _ := call("/api/proxies/save", `{"id":"`+px.ID+`","name":"Office","url":"127.0.0.1:7891","user":"me"}`); code != 200 {
		t.Fatal(code)
	}
	if got := settings.Load().Proxies[0]; got.Pass != pass || got.URL != "127.0.0.1:7891" {
		t.Fatalf("after an edit: %+v", got)
	}
	// a name twice, and a login in the address, are refused
	if code, _ := call("/api/proxies/save", `{"name":"office","url":"127.0.0.1:1"}`); code != 400 {
		t.Fatalf("a second Office: %d", code)
	}
	if code, _ := call("/api/proxies/save", `{"name":"B","url":"http://u:p@127.0.0.1:1"}`); code != 400 {
		t.Fatalf("a login in the address: %d", code)
	}
	// chosen by Settings and by a provider: deletion is refused, naming both
	ref := settings.ProxyRef(px.ID)
	cur := settings.Load()
	cur.Proxy = ref
	if err := settings.Save(cur); err != nil {
		t.Fatal(err)
	}
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"m"}, Proxy: ref}); err != nil {
		t.Fatal(err)
	}
	code, body = call("/api/proxies/delete", `{"id":"`+px.ID+`"}`)
	if code != 409 || !strings.Contains(body, "global") || !strings.Contains(body, "Relay") {
		t.Fatalf("delete in use: %d %s", code, body)
	}
	// a provider can't choose one that isn't there
	if err := provider.Save(provider.Provider{ID: "relay2", Name: "Relay2", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"m"}, Proxy: "@nope"}); err == nil {
		t.Fatal("a provider saved with a proxy that isn't there")
	}
	// let go of both: Sync and backup's own proxy still holds it
	cur = settings.Load()
	cur.Proxy, cur.SyncProxy = "", ref
	if err := settings.Save(cur); err != nil {
		t.Fatal(err)
	}
	provider.Save(provider.Provider{ID: "relay", Name: "Relay", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"m"}})
	if code, body := call("/api/proxies/delete", `{"id":"`+px.ID+`"}`); code != 409 || !strings.Contains(body, `"sync"`) {
		t.Fatalf("delete while sync uses it: %d %s", code, body)
	}
	cur = settings.Load()
	cur.SyncProxy = ""
	settings.Save(cur)
	if code, body := call("/api/proxies/delete", `{"id":"`+px.ID+`"}`); code != 200 || len(state().SavedProxies) != 0 {
		t.Fatalf("delete: %d %s", code, body)
	}
}

// The check goes through the proxy named, with its login, and says whether
// it was reached and how long it took; an unsaved one is checked as typed.
func TestSavedProxyTest(t *testing.T) {
	call, state := proxiesRig(t)
	client, proxyURL, asked := proxyCheckRig(t)
	old := proxyTestClient
	proxyTestClient = client
	t.Cleanup(func() { proxyTestClient = old })
	_, body := call("/api/proxies/test", `{"url":"`+proxyURL+`"}`)
	var out proxyTestJSON
	if err := json.Unmarshal([]byte(body), &out); err != nil || !out.OK || out.IP != "203.0.113.9" || *asked != 1 {
		t.Fatalf("typed: %s (%v), asked %d", body, err, *asked)
	}
	call("/api/proxies/save", `{"name":"Up","url":"`+proxyURL+`"}`)
	call("/api/proxies/save", `{"name":"Down","url":"http://127.0.0.1:1"}`)
	for _, p := range state().SavedProxies {
		_, body := call("/api/proxies/test", `{"id":"`+p.ID+`"}`)
		var out proxyTestJSON
		json.Unmarshal([]byte(body), &out)
		if (p.Name == "Up") != out.OK {
			t.Fatalf("%s: %s", p.Name, body)
		}
	}
	for _, p := range state().SavedProxies {
		if p.Check == nil || (p.Name == "Up") != p.Check.OK {
			t.Fatalf("the last check of %s isn't kept: %+v", p.Name, p.Check)
		}
	}
}

// A proxy's latency is the round trip through it to the trace page, the
// same on a first Test, which dials, as on the next, which doesn't: a
// slow dial is left out, a slow answer is in. The exit's country comes
// with it.
func TestSavedProxyLatencyIsTheRoundTrip(t *testing.T) {
	call, _ := proxiesRig(t)
	const answer, dialing = 100 * time.Millisecond, 1500 * time.Millisecond
	proxy := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		time.Sleep(answer)
		fmt.Fprint(rw, "fl=1\nip=203.0.113.9\nloc=JP\n")
	}))
	t.Cleanup(proxy.Close)
	old := proxyTraceURL
	proxyTraceURL = "http://trace.example.invalid/cdn-cgi/trace"
	t.Cleanup(func() { proxyTraceURL = old })
	base := &http.Transport{Proxy: netproxy.Func}
	dial := (&net.Dialer{}).DialContext
	var dials atomic.Int32
	base.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		dials.Add(1)
		time.Sleep(dialing)
		return dial(ctx, network, addr)
	}
	t.Cleanup(base.CloseIdleConnections)
	oldClient := proxyTestClient
	proxyTestClient = &http.Client{Transport: netproxy.Dispatch(base)}
	t.Cleanup(func() { proxyTestClient = oldClient })
	call("/api/proxies/save", `{"name":"Tokyo","url":"`+proxy.URL+`"}`)
	id := settings.Load().Proxies[0].ID
	for i := range 2 {
		_, body := call("/api/proxies/test", `{"id":"`+id+`"}`)
		var out proxyTestJSON
		if err := json.Unmarshal([]byte(body), &out); err != nil || !out.OK || out.Loc != "JP" || out.IP != "203.0.113.9" {
			t.Fatalf("test %d: %s", i, body)
		}
		if out.Ms < answer.Milliseconds() || out.Ms >= dialing.Milliseconds() {
			t.Fatalf("test %d took %d ms; want the answer's %v and not the dial's %v", i, out.Ms, answer, dialing)
		}
	}
	if dials.Load() == 0 {
		t.Fatal("the proxy was never dialled, so its dial wasn't left out")
	}
}

// An SSH server is saved from its host, user and password: the save logs
// in first, so a refused login is said there and nothing is kept, and a
// kept one shows the host key it trusts. Its test goes through the
// server; the page is never sent the password.
func TestSavedSSHProxyAPI(t *testing.T) {
	call, state := proxiesRig(t)
	client, _, _ := proxyCheckRig(t)
	old := proxyTestClient
	proxyTestClient = client
	t.Cleanup(func() { proxyTestClient = old })
	srv := sshtest.Start(t, sshtest.Options{User: "root", Pass: "s3cret", Handler: http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		fmt.Fprint(rw, "fl=1\nip=192.0.2.44\nloc=JP\n")
	})})

	code, body := call("/api/proxies/save", `{"name":"VPS","url":"`+srv.URL+`","user":"root","pass":"wrong","key":""}`)
	var refused map[string]string
	json.Unmarshal([]byte(body), &refused)
	if code != 400 || refused["code"] != "proxy_why" || !strings.Contains(refused["why"], "turned the login away") || refused["addr"] != srv.Addr {
		t.Fatalf("a refused login: %d %s", code, body)
	}
	if len(state().SavedProxies) != 0 {
		t.Fatal("a proxy whose login was refused was kept")
	}

	code, body = call("/api/proxies/save", `{"name":"VPS","url":"`+srv.URL+`","user":"root","pass":"s3cret","key":""}`)
	if code != 200 || strings.Contains(body, "s3cret") {
		t.Fatalf("save: %d %s", code, body)
	}
	ps := state().SavedProxies
	if len(ps) != 1 || !strings.HasPrefix(ps[0].HostKey, "SHA256:") || !ps[0].HasPass {
		t.Fatalf("state: %+v", ps)
	}
	t.Cleanup(func() { netproxy.CloseSSH(ps[0].ID) })
	_, body = call("/api/proxies/test", `{"id":"`+ps[0].ID+`"}`)
	var out proxyTestJSON
	if err := json.Unmarshal([]byte(body), &out); err != nil || !out.OK || out.IP != "192.0.2.44" {
		t.Fatalf("test through the SSH server: %s", body)
	}
	if got := srv.Targets(); len(got) == 0 || got[len(got)-1] != "trace.example.invalid:80" {
		t.Fatalf("the server was asked for %v", got)
	}

	// typed where an HTTP proxy goes, the same server says what it is
	_, body = call("/api/proxies/test", `{"url":"http://`+srv.Addr+`"}`)
	out = proxyTestJSON{}
	json.Unmarshal([]byte(body), &out)
	if out.OK || !strings.Contains(out.Why, "is an SSH server") || out.Addr != srv.Addr {
		t.Fatalf("an SSH server as an HTTP proxy: %s", body)
	}
}

// A server that lets magpie log in but won't forward says so about the
// server, not about the tunnel's local port: OpenSSH with
// AllowTcpForwarding no refuses the channel, and macOS 27's sshd hangs up
// the whole connection.
func TestSavedSSHProxyThatWontForward(t *testing.T) {
	call, state := proxiesRig(t)
	client, _, _ := proxyCheckRig(t)
	old := proxyTestClient
	proxyTestClient = client
	t.Cleanup(func() { proxyTestClient = old })
	for _, how := range []string{"prohibit", "hangup"} {
		srv := sshtest.Start(t, sshtest.Options{User: "root", Pass: "pw", Forward: how})
		if code, body := call("/api/proxies/save", `{"name":"`+how+`","url":"`+srv.URL+`","user":"root","pass":"pw"}`); code != 200 {
			t.Fatalf("%s: save %d %s", how, code, body)
		}
		var id string
		for _, p := range state().SavedProxies {
			if p.Name == how {
				id = p.ID
			}
		}
		t.Cleanup(func() { netproxy.CloseSSH(id) })
		_, body := call("/api/proxies/test", `{"id":"`+id+`"}`)
		var out proxyTestJSON
		json.Unmarshal([]byte(body), &out)
		if out.OK || !strings.Contains(out.Why, "won't forward") || out.Addr != srv.Addr {
			t.Errorf("%s: %s", how, body)
		}
		// the same before it is saved
		_, body = call("/api/proxies/test", `{"url":"`+srv.URL+`","user":"root","pass":"pw"}`)
		out = proxyTestJSON{}
		json.Unmarshal([]byte(body), &out)
		if out.OK || !strings.Contains(out.Why, "won't forward") || out.Addr != srv.Addr {
			t.Errorf("%s, unsaved: %s", how, body)
		}
	}
}

// A sign-in's Test checks the proxy it is about to go through, as it
// would go (YaCo on Discord: set the proxy, test it, then sign in). One
// that names a proxy is checked through that proxy alone: a dead one
// fails, and nothing goes direct in its place. "direct" is checked
// direct and says so; "" is the global proxy, dead or direct as set.
func TestSignInProxyChoiceTest(t *testing.T) {
	call, state := proxiesRig(t)
	client, proxyURL, asked := proxyCheckRig(t)
	old := proxyTestClient
	proxyTestClient = client
	t.Cleanup(func() { proxyTestClient = old })
	test := func(choice string) proxyTestJSON {
		t.Helper()
		b, _ := json.Marshal(map[string]string{"choice": choice})
		code, body := call("/api/proxies/test", string(b))
		var out proxyTestJSON
		if err := json.Unmarshal([]byte(body), &out); code != 200 || err != nil {
			t.Fatalf("%q: %d %s", choice, code, body)
		}
		return out
	}
	const dead = "http://127.0.0.1:1"
	if out := test(proxyURL); !out.OK || out.Direct || out.IP != "203.0.113.9" || *asked != 1 {
		t.Fatalf("through the proxy: %+v, asked %d", out, *asked)
	}
	if out := test("direct"); !out.OK || !out.Direct || out.IP != "198.51.100.7" || *asked != 1 {
		t.Fatalf("direct: %+v, asked %d", out, *asked)
	}
	// a dead proxy fails, its request never sent direct instead
	if out := test(dead); out.OK || out.Direct || out.IP != "" || out.Error == "" {
		t.Fatalf("a dead proxy: %+v", out)
	}
	call("/api/proxies/save", `{"name":"Up","url":"`+proxyURL+`"}`)
	id := state().SavedProxies[0].ID
	if out := test(settings.ProxyRef(id)); !out.OK || out.Direct || *asked != 2 {
		t.Fatalf("a saved proxy: %+v, asked %d", out, *asked)
	}
	if out := test("@gone"); out.OK || out.IP != "" {
		t.Fatalf("a saved proxy that isn't there: %+v", out)
	}
	if out := test("ftp://127.0.0.1:1"); out.OK || out.IP != "" {
		t.Fatalf("a proxy magpie can't use: %+v", out)
	}
	// the global proxy, as Settings sets it
	for _, c := range []struct {
		global string
		ok     bool
		direct bool
	}{{dead, false, false}, {"direct", true, true}, {settings.ProxyRef(id), true, false}} {
		cur := settings.Load()
		cur.Proxy = c.global
		if err := settings.Save(cur); err != nil {
			t.Fatal(err)
		}
		if out := test(""); out.OK != c.ok || out.Direct != c.direct || !c.direct && out.IP == "198.51.100.7" {
			t.Fatalf("global %q: %+v", c.global, out)
		}
	}
}

// A failover group is saved from its proxies' ids, shown with them and
// the one it goes through, tested through the group (the first one down,
// the next carries it), and holds its proxies: one it holds can't be
// deleted, and a group can't be made of groups or of one proxy.
func TestSavedProxyGroup(t *testing.T) {
	call, state := proxiesRig(t)
	client, proxyURL, asked := proxyCheckRig(t)
	old := proxyTestClient
	proxyTestClient = client
	t.Cleanup(func() { proxyTestClient = old })
	call("/api/proxies/save", `{"name":"Down","url":"http://127.0.0.1:1"}`)
	call("/api/proxies/save", `{"name":"Up","url":"`+proxyURL+`"}`)
	ids := map[string]string{}
	for _, p := range state().SavedProxies {
		ids[p.Name] = p.ID
	}
	down, up := ids["Down"], ids["Up"]
	for _, bad := range []string{
		`{"name":"One","members":["` + up + `"]}`,
		`{"name":"Gone","members":["` + up + `","pxnope"]}`,
		`{"name":"Twice","members":["` + up + `","` + up + `"]}`,
		`{"name":"Odd","members":["` + up + `","` + down + `"],"mode":"random"}`,
	} {
		if code, body := call("/api/proxies/save", bad); code != 400 {
			t.Fatalf("%s saved: %d %s", bad, code, body)
		}
	}
	code, body := call("/api/proxies/save", `{"name":"Either","members":["`+down+`","`+up+`"]}`)
	if code != 200 {
		t.Fatalf("save: %d %s", code, body)
	}
	var g savedProxyJSON
	for _, p := range state().SavedProxies {
		if p.Name == "Either" {
			g = p
		}
	}
	if strings.Join(g.Members, ",") != down+","+up || g.Mode != "" || g.URL != "" || g.Using != down {
		t.Fatalf("the group: %+v", g)
	}
	if got := settings.Load().Proxies[2]; got.URL != "http://127.0.0.1:1" {
		t.Fatalf("an older magpie reads it as its first proxy: %+v", got)
	}
	_, body = call("/api/proxies/test", `{"id":"`+g.ID+`"}`)
	var out proxyTestJSON
	if err := json.Unmarshal([]byte(body), &out); err != nil || !out.OK || *asked != 1 {
		t.Fatalf("tested through the group: %s, asked %d", body, *asked)
	}
	if p := state().SavedProxies[2]; p.Using != up {
		t.Fatalf("goes through %q after Down failed, not Up", p.Using)
	}
	// a proxy it holds is in use; the group isn't a proxy another holds
	if code, body := call("/api/proxies/delete", `{"id":"`+up+`"}`); code != 409 || !strings.Contains(body, "group") {
		t.Fatalf("delete a proxy the group holds: %d %s", code, body)
	}
	for _, p := range state().SavedProxies {
		if p.ID == up && (len(p.Uses) != 1 || p.Uses[0].Where != "group" || p.Uses[0].Group != g.ID) {
			t.Fatalf("Up's uses: %+v", p.Uses)
		}
	}
	if code, body := call("/api/proxies/save", `{"name":"Nested","members":["`+g.ID+`","`+up+`"]}`); code != 400 {
		t.Fatalf("a group of groups: %d %s", code, body)
	}
	if code, body := call("/api/proxies/save", `{"id":"`+up+`","name":"Up","members":["`+down+`","`+g.ID+`"]}`); code != 400 {
		t.Fatalf("a proxy the group holds made a group: %d %s", code, body)
	}
	// in latency mode, then gone: its proxies are free
	if code, body := call("/api/proxies/save", `{"id":"`+g.ID+`","name":"Either","members":["`+up+`","`+down+`"],"mode":"latency"}`); code != 200 {
		t.Fatalf("edit: %d %s", code, body)
	}
	if got := settings.Load().Proxies[2]; got.Mode != settings.ProxyLowestLatency || got.Members[0] != up || got.URL != proxyURL {
		t.Fatalf("after the edit: %+v", got)
	}
	if code, body := call("/api/proxies/delete", `{"id":"`+g.ID+`"}`); code != 200 {
		t.Fatalf("delete the group: %d %s", code, body)
	}
	if code, body := call("/api/proxies/delete", `{"id":"`+up+`"}`); code != 200 {
		t.Fatalf("delete Up once the group is gone: %d %s", code, body)
	}
}

// A provider's Custom proxy is tested from its editor as typed, before it
// is saved (7up6666 on X): the address with the login typed beside it,
// which reaches the proxy as its Proxy-Authorization and nowhere else (not
// in the answer, a failure's either). It is refused as the provider's Save
// refuses it: an SSH server is a saved proxy's, and nothing logs in to it
// here; an address that isn't a proxy says what one looks like. Nothing
// is saved or kept.
func TestProviderCustomProxyTest(t *testing.T) {
	call, state := proxiesRig(t)
	proxyTestsMu.Lock()
	before := len(proxyTests)
	proxyTestsMu.Unlock()
	const user, pass = "me", "p@ss:w/rd%20 x"
	var auths []string
	direct := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		fmt.Fprint(rw, "fl=1\nip=198.51.100.7\nloc=CN\n")
	}))
	t.Cleanup(direct.Close)
	proxy := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		got := r.Header.Get("Proxy-Authorization")
		auths = append(auths, got)
		if u, p, ok := (&http.Request{Header: http.Header{"Authorization": {got}}}).BasicAuth(); !ok || u != user || p != pass {
			rw.Header().Set("Proxy-Authenticate", `Basic realm="test"`)
			http.Error(rw, "login", http.StatusProxyAuthRequired)
			return
		}
		fmt.Fprint(rw, "fl=1\nip=203.0.113.9\nloc=JP\n")
	}))
	t.Cleanup(proxy.Close)
	oldURL := proxyTraceURL
	proxyTraceURL = "http://trace.example.invalid/cdn-cgi/trace"
	t.Cleanup(func() { proxyTraceURL = oldURL })
	base := &http.Transport{Proxy: netproxy.Func}
	dial := (&net.Dialer{}).DialContext
	base.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if addr == "trace.example.invalid:80" {
			addr = direct.Listener.Addr().String()
		}
		return dial(ctx, network, addr)
	}
	t.Cleanup(base.CloseIdleConnections)
	old := proxyTestClient
	proxyTestClient = &http.Client{Transport: netproxy.Dispatch(base)}
	t.Cleanup(func() { proxyTestClient = old })
	test := func(in map[string]any) (int, string, proxyTestJSON) {
		t.Helper()
		in["custom"] = true
		b, _ := json.Marshal(in)
		code, body := call("/api/proxies/test", string(b))
		var out proxyTestJSON
		json.Unmarshal([]byte(body), &out)
		if strings.Contains(body, pass) || strings.Contains(body, "w%2Frd") {
			t.Errorf("the password is in the answer: %s", body)
		}
		return code, body, out
	}

	if code, body, out := test(map[string]any{"url": proxy.URL, "user": user, "pass": pass}); code != 200 || !out.OK || out.IP != "203.0.113.9" || out.Loc != "JP" {
		t.Fatalf("through it with its login: %d %s", code, body)
	}
	if want := "Basic " + basic(user, pass); len(auths) != 1 || auths[0] != want {
		t.Fatalf("the proxy was asked with %q, want %q", auths, want)
	}
	// the login turned away says so, its password nowhere
	if code, body, out := test(map[string]any{"url": proxy.URL, "user": user, "pass": pass + "!"}); code != 200 || out.OK || !strings.Contains(out.Why, "username and password") {
		t.Fatalf("a wrong password: %d %s", code, body)
	}
	if code, body, out := test(map[string]any{"url": proxy.URL}); code != 200 || out.OK {
		t.Fatalf("no login: %d %s", code, body)
	}
	// nothing answers there: a failure that names the address, not its login
	if code, body, out := test(map[string]any{"url": "http://127.0.0.1:1", "user": user, "pass": pass}); code != 200 || out.OK || out.Error == "" {
		t.Fatalf("a dead proxy: %d %s", code, body)
	}

	// an SSH server is refused as the provider's Save refuses it, before
	// anything connects to it
	var dialed atomic.Int32
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			dialed.Add(1)
			c.Write([]byte("SSH-2.0-OpenSSH_9.6\r\n"))
			c.Close()
		}
	}()
	if code, body, _ := test(map[string]any{"url": "ssh://" + ln.Addr().String(), "user": user, "pass": pass}); code != 400 || !strings.Contains(body, "saved proxy") || dialed.Load() != 0 {
		t.Fatalf("an SSH server: %d %s, dialed %d", code, body, dialed.Load())
	}
	for _, bad := range []string{"", "ftp://127.0.0.1:21", "http://"} {
		if code, body, _ := test(map[string]any{"url": bad, "user": user, "pass": pass}); code != 400 || !strings.Contains(body, "proxy must look like") {
			t.Errorf("%q: %d %s", bad, code, body)
		}
	}
	if len(state().SavedProxies) != 0 {
		t.Fatalf("a test saved a proxy: %+v", state().SavedProxies)
	}
	proxyTestsMu.Lock()
	kept := len(proxyTests)
	proxyTestsMu.Unlock()
	if kept != before {
		t.Fatalf("a test was kept: %d, %d before", kept, before)
	}
}

func basic(user, pass string) string {
	r := &http.Request{Header: http.Header{}}
	r.SetBasicAuth(user, pass)
	return strings.TrimPrefix(r.Header.Get("Authorization"), "Basic ")
}
