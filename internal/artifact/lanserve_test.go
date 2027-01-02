package artifact

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

type lanAnswer struct {
	status int
	body   string
	header http.Header
}

// lanDo sends a request as a guest's browser would, changed by with.
func lanDo(t *testing.T, method, url, body string, with ...func(*http.Request)) lanAnswer {
	t.Helper()
	var in io.Reader
	if body != "" {
		in = strings.NewReader(body)
	}
	r, err := http.NewRequest(method, url, in)
	if err != nil {
		t.Fatal(err)
	}
	if method == http.MethodPost {
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", "http://"+r.URL.Host)
	}
	for _, fn := range with {
		fn(r)
	}
	c := http.Client{Timeout: 20 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := c.Do(r)
	if err != nil {
		return lanAnswer{} // no port is open, or the answer was cut
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return lanAnswer{res.StatusCode, string(b), res.Header}
}

func lanGet(t *testing.T, url string, with ...func(*http.Request)) lanAnswer {
	t.Helper()
	return lanDo(t, http.MethodGet, url, "", with...)
}

// lanFrameURL is where the view at link has the page itself.
func lanFrameURL(t *testing.T, link string) string {
	t.Helper()
	v := lanGet(t, link)
	i := strings.Index(v.body, `"src":"`)
	if v.status != 200 || i < 0 {
		t.Fatalf("the view: %d %.200s", v.status, v.body)
	}
	at, _, _ := strings.Cut(v.body[i+len(`"src":"`):], `"`)
	u, _ := url.Parse(link)
	return "http://" + u.Host + at
}

func lanFrame(t *testing.T, link string) lanAnswer {
	t.Helper()
	return lanGet(t, lanFrameURL(t, link))
}

func header(k string, vs ...string) func(*http.Request) {
	return func(r *http.Request) { r.Header[http.CanonicalHeaderKey(k)] = vs }
}

func host(h string) func(*http.Request) { return func(r *http.Request) { r.Host = h } }

// A request is answered for the connection it came on, the Host and the
// Origin it has. Each here is one that is answered, with one thing changed,
// and is told what a link to nothing is told.
func TestLANRefusals(t *testing.T) {
	sandbox(t)
	onLAN(t)
	a := lanPublish(t, "Plan", "<!doctype html><p>one")
	other := lanPublish(t, "Secret", "<!doctype html><p>not shared")
	link := lanShared(t, a)
	u, _ := url.Parse(link)
	at, port := "http://"+u.Host, u.Port()
	frame := lanFrameURL(t, link)
	nothing := lanGet(t, at+"/nothing-of-the-kind")
	if nothing.status != 404 || !strings.Contains(nothing.body, lanNothing["en"]) {
		t.Fatalf("a link to nothing: %+v", nothing)
	}
	const list = `{"op":"list"}`
	for name, got := range map[string]lanAnswer{
		"the view":                      lanGet(t, link),
		"the view with its own origin":  lanGet(t, link, header("Origin", at)),
		"who I am":                      lanGet(t, link+"now"),
		"the page":                      lanGet(t, frame),
		"the page's own fetch":          lanGet(t, frame, header("Origin", "null")),
		"the comments":                  lanDo(t, "POST", link+"comments", list),
		"the comments, as a browser":    lanDo(t, "POST", link+"comments", list, header("Sec-Fetch-Site", "same-origin")),
		"the view, head":                lanDo(t, "HEAD", link, ""),
		"the view for a gateway's user": lanGet(t, link, header("Cookie", "magpie=abc"), header("Authorization", "Bearer x")),
	} {
		if got.status != 200 {
			t.Errorf("%s: %d", name, got.status)
		}
	}
	refused := map[string]lanAnswer{
		"another name for this address":      lanGet(t, link, host("rebound.example:"+port)),
		"another name, localhost":            lanGet(t, link, host("localhost:"+port)),
		"another port in the Host":           lanGet(t, link, host("127.0.0.1:1")),
		"no port in the Host":                lanGet(t, link, host("127.0.0.1")),
		"the page under another name":        lanGet(t, frame, host("rebound.example:"+port)),
		"another site's page":                lanGet(t, link, header("Origin", "http://evil.example")),
		"another port's page":                lanGet(t, link, header("Origin", "http://127.0.0.1:1")),
		"a sandboxed page":                   lanGet(t, link, header("Origin", "null")),
		"two origins":                        lanGet(t, link, header("Origin", at, "null")),
		"another site's page, the frame":     lanGet(t, frame, header("Origin", "http://evil.example")),
		"who I am, for a sandboxed page":     lanGet(t, link+"now", header("Origin", "null")),
		"comments from no page":              lanDo(t, "POST", link+"comments", list, func(r *http.Request) { r.Header.Del("Origin") }),
		"comments from the page itself":      lanDo(t, "POST", link+"comments", list, header("Origin", "null")),
		"comments from another site":         lanDo(t, "POST", link+"comments", list, header("Origin", "http://evil.example")),
		"comments a browser calls another's": lanDo(t, "POST", link+"comments", list, header("Sec-Fetch-Site", "cross-site")),
		"comments as a form sends them":      lanDo(t, "POST", link+"comments", list, header("Content-Type", "text/plain")),
		"a name from the page itself":        lanDo(t, "POST", link+"name", `{"name":"Ada"}`, header("Origin", "null")),
		"a method of no use":                 lanDo(t, "PUT", link, "x"),
		"another method of no use":           lanDo(t, "OPTIONS", link, "", header("Origin", "http://evil.example")),
		"the page, posted to":                lanDo(t, "POST", frame, "{}"),
		"a wrong token":                      lanGet(t, at+"/"+newLANToken()+"/"),
		"the artifact's id for a token":      lanGet(t, at+"/"+a.ID+"/"),
		"the page's key for a token":         lanGet(t, strings.Replace(strings.TrimSuffix(frame, "1/"), "/p/", "/", 1)),
		"the token for the page's key":       lanGet(t, at+"/p/"+strings.Trim(u.Path, "/")+"/1/"),
		"no token":                           lanGet(t, at+"/"),
		"a token of nothing":                 lanGet(t, at+"//"),
		"another version of the page":        lanGet(t, strings.TrimSuffix(frame, "1/")+"2/"),
		"a file the page hasn't":             lanGet(t, frame+"nope.js"),
		"a file above it":                    lanGet(t, frame+"..%2f..%2fmeta.json"),
		"the page as the gateway has it":     lanGet(t, at+"/a/"+a.ID+"/"),
		"a page that isn't shared":           lanGet(t, at+"/a/"+other.ID+"/"),
		"the list of artifacts":              lanGet(t, at+"/api/artifacts"),
		"the gateway's models":               lanGet(t, at+"/v1/models", header("Authorization", "Bearer magpie")),
		"the page's data":                    lanGet(t, link+"db"),
		"the page's shell":                   lanDo(t, "POST", link+"shell", `{"op":"lan-off"}`),
		"the page's tools":                   lanDo(t, "POST", link+"mcp", `{}`),
	}
	for _, k := range lanForwarded {
		refused["through a proxy, "+k] = lanGet(t, link, header(k, "203.0.113.9"))
	}
	for name, got := range refused {
		if got.status != 404 || got.body != nothing.body && got.body != "" || got.header.Get("Set-Cookie") != "" {
			t.Errorf("%s: %d %.80s", name, got.status, got.body)
		}
	}
	// a proxy's form of a request: the address in the line, not the Host
	c, err := net.Dial("tcp4", u.Host)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	fmt.Fprintf(c, "GET http://%s%s HTTP/1.1\r\nHost: %s\r\nConnection: close\r\n\r\n", u.Host, u.Path, u.Host)
	b, _ := io.ReadAll(c)
	if !strings.HasPrefix(string(b), "HTTP/1.1 404") {
		t.Errorf("a request as a proxy gets it: %.40s", b)
	}
}

// The connection itself: it came to an address the pages are served at,
// from this network.
func TestLANConnections(t *testing.T) {
	here := netip.MustParseAddrPort("192.168.1.5:3428")
	was := lanUp.Load()
	lanUp.Store(&map[netip.AddrPort]netip.Prefix{here: netip.MustParsePrefix("192.168.1.5/24")})
	defer lanUp.Store(was)
	ask := func(to, from string) bool {
		r := httptest.NewRequest("GET", "/x/", nil)
		r.Host, r.RemoteAddr = to, from // under the name of where it came, so that alone refuses nothing
		a, err := net.ResolveTCPAddr("tcp", to)
		if err != nil {
			t.Fatal(err)
		}
		return lanAllowed(r.WithContext(context.WithValue(r.Context(), http.LocalAddrContextKey, net.Addr(a))), false)
	}
	for from, want := range map[string]bool{
		"192.168.1.9:50000":          true,
		"10.0.0.9:50000":             true, // another part of the network
		"[::ffff:192.168.1.9]:50000": true,
		"192.168.1.5:50000":          true, // this computer
		"203.0.113.9:50000":          false,
		"169.254.1.1:50000":          false,
		"127.0.0.1:50000":            false,
		"[fd00::9]:50000":            false,
		"":                           false,
	} {
		if got := ask("192.168.1.5:3428", from); got != want {
			t.Errorf("from %q: %v", from, got)
		}
	}
	if ask("192.168.1.6:3428", "192.168.1.9:50000") || ask("192.168.1.5:3429", "192.168.1.9:50000") {
		t.Error("an address the pages aren't served at answers")
	}
	r := httptest.NewRequest("GET", "/x/", nil)
	r.Host, r.RemoteAddr = here.String(), "192.168.1.9:50000"
	if lanAllowed(r, false) {
		t.Error("a request of no known connection is answered")
	}
}

// A guest is given the page, its files and the libraries it names, with
// nothing of the owner's or of this computer's.
func TestLANGuestPage(t *testing.T) {
	dir := sandbox(t)
	onLAN(t)
	if err := os.MkdirAll(filepath.Join(dir, "_libs"), 0o700); err != nil {
		t.Fatal(err)
	}
	for name, s := range map[string]string{"mine.js": "window.mine = 1", "private.js": "window.secret = 1"} {
		if err := os.WriteFile(filepath.Join(dir, "_libs", name), []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	caps, err := ParseCapabilities([]byte(`{"db":{},"comments":{}}`))
	if err != nil {
		t.Fatal(err)
	}
	a, err := PublishPage(Publish{Title: "Plan </title><script>alert(1)</script>", Agent: "claude", Cwd: "/Users/ada/secret-project", Capabilities: caps,
		Page:  []byte(`<!doctype html><script src="/a/_libs/chart.js"></script><script src="/a/_libs/mine.js"></script><script src="app.tsx"></script><p>one`),
		Files: map[string][]byte{"app.tsx": []byte("const n: number = 1; window.n = n"), "data.csv": []byte("a,b")}})
	if err != nil {
		t.Fatal(err)
	}
	link := lanShared(t, a)
	view, frame := lanGet(t, link), lanFrameURL(t, link)
	page := lanGet(t, frame)
	l, _ := LANShared(a.ID)
	own, _ := PageToken(a.ID)
	shell, _ := ShellToken(a.ID)
	for name, got := range map[string]lanAnswer{"the view": view, "the page": page} {
		for what, no := range map[string]string{"the artifact's id": a.ID, "the link's id": l.ID, "the agent's folder": "secret-project", "the store's folder": dir, "the page's token here": own, "the viewer's token": shell} {
			if strings.Contains(got.body, no) {
				t.Errorf("%s says %s", name, what)
			}
		}
		if got.header.Get("Cache-Control") != "no-store" || got.header.Get("Referrer-Policy") != "no-referrer" || got.header.Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s: %v", name, got.header)
		}
	}
	if strings.Contains(page.body, l.Token) {
		t.Error("the page is told the link's token")
	}
	if strings.Contains(view.body, "<script>alert(1)") || !strings.Contains(view.body, "&lt;script&gt;alert(1)") {
		t.Error("the page's title is markup in the view")
	}
	if csp := view.header.Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'none'") || !strings.Contains(csp, "frame-ancestors 'none'") || strings.Contains(strings.Split(csp, "style-src")[0], "unsafe") || view.header.Get("X-Frame-Options") != "DENY" {
		t.Errorf("the view's policy: %s", csp)
	}
	if csp := page.header.Get("Content-Security-Policy"); !strings.HasPrefix(csp, "sandbox ") || strings.Contains(csp, "allow-same-origin") || strings.Contains(csp, "allow-top-navigation") {
		t.Errorf("the page's sandbox: %s", csp)
	}
	if !strings.Contains(view.body, `"part":true`) {
		t.Error("the guest isn't told that the page can do more on its own computer")
	}
	if !strings.Contains(page.body, `src="./_libs/chart.js"`) || strings.Contains(page.body, `"/a/_libs/`) {
		t.Errorf("the libraries are named at the gateway's address: %.300s", page.body)
	}
	for name, want := range map[string]string{"_libs/chart.js": "Chart", "_libs/mine.js": "window.mine", "app.tsx": "window.n", "data.csv": "a,b"} {
		got := lanGet(t, frame+name)
		if got.status != 200 || !strings.Contains(got.body, want) || got.header.Get("Content-Security-Policy") != lanPageCSP {
			t.Errorf("%s: %d %.60s %v", name, got.status, got.body, got.header)
		}
	}
	if got := lanGet(t, frame+"app.tsx"); strings.Contains(got.body, ": number") || got.header.Get("Content-Type") != "text/javascript; charset=utf-8" {
		t.Errorf("a script that isn't compiled: %s %.60s", got.header.Get("Content-Type"), got.body)
	}
	if got := lanGet(t, frame+"_libs/private.js"); got.status != 404 {
		t.Errorf("a library of the user's that the page doesn't name: %d", got.status)
	}
	if got := lanGet(t, frame+"_libs/manifest.json"); got.status != 404 {
		t.Errorf("the list of the user's libraries: %d %.80s", got.status, got.body)
	}
	rt := page.body
	for _, name := range []string{"db", "mcp", "files", "sample", "session", "call", "server", "network"} {
		if strings.Contains(rt, `"`+name+`":{`) {
			t.Errorf("a guest's page has %s", name)
		}
	}

	// an asset, at the address the page has it; another page's only while
	// that one is shared
	mine, err := UploadAsset(a.ID, png, "image/png")
	if err != nil {
		t.Fatal(err)
	}
	b := lanPublish(t, "Two", "<!doctype html><p>two")
	theirs, err := UploadAsset(b.ID, png, "image/png")
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(link)
	at := "http://" + u.Host + "/_blob/"
	if got := lanGet(t, at+mine.ID, header("Origin", "null")); got.status != 200 || got.body != string(png) || got.header.Get("Content-Type") != "image/png" {
		t.Errorf("the page's asset: %d", got.status)
	}
	if got := lanGet(t, at+theirs.ID); got.status != 404 {
		t.Errorf("an asset of a page that isn't shared: %d", got.status)
	}
	lanShared(t, b)
	for range 12 { // whichever of the two is looked at first
		if one, two := lanGet(t, at+mine.ID).status, lanGet(t, at+theirs.ID).status; one != 200 || two != 200 {
			t.Fatalf("the assets of two shared pages: %d, %d", one, two)
		}
	}
	if got := lanGet(t, at+strings.Repeat("a", len(mine.ID))); got.status != 404 {
		t.Errorf("an asset no page has: %d", got.status)
	}
}

// Stopped, a page is gone from its next request on: what is on its way is
// cut, and with nothing shared the port is closed. The other pages stay.
func TestLANStops(t *testing.T) {
	sandbox(t)
	onLAN(t)
	big := make([]byte, 48<<20)
	a, err := PublishPage(Publish{Title: "Plan", Page: []byte("<!doctype html><p>one"), Files: map[string][]byte{"big.bin": big}})
	if err != nil {
		t.Fatal(err)
	}
	b := lanPublish(t, "Two", "<!doctype html><p>two")
	link, two := lanShared(t, a), lanShared(t, b)
	frame := lanFrameURL(t, link)

	res, err := http.Get(frame + "big.bin")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if _, err := io.ReadFull(res.Body, make([]byte, 1000)); err != nil {
		t.Fatal(err)
	}
	if err := UnshareLAN(a.ID); err != nil {
		t.Fatal(err)
	}
	for name, u := range map[string]string{"the view": link, "who I am": link + "now", "the page": frame, "a file": frame + "big.bin"} {
		if got := lanGet(t, u); got.status != 404 {
			t.Errorf("stopped, %s: %d", name, got.status)
		}
	}
	if got := lanDo(t, "POST", link+"comments", `{"op":"list"}`); got.status != 404 {
		t.Errorf("stopped, the comments: %d", got.status)
	}
	time.Sleep(2 * lanRecheck)
	n, err := io.Copy(io.Discard, res.Body)
	if err == nil || n+1000 >= int64(len(big)) {
		t.Errorf("a file on its way goes on to its end: %d of %d, %v", n+1000, len(big), err)
	}
	if got := lanGet(t, two).status; got != 200 {
		t.Errorf("the other page: %d", got)
	}
	if got := read(t, a.ID, 1, ""); !strings.Contains(got, "<p>one") {
		t.Error("the page itself is gone")
	}

	u, _ := url.Parse(two)
	idle, err := net.Dial("tcp4", u.Host)
	if err != nil {
		t.Fatal(err)
	}
	defer idle.Close()
	// kept open after an answer, which the server lets be for a minute
	fmt.Fprintf(idle, "HEAD %snow HTTP/1.1\r\nHost: %s\r\n\r\n", u.Path, u.Host)
	kept := bufio.NewReader(idle)
	if res, err := http.ReadResponse(kept, &http.Request{Method: "HEAD"}); err != nil || res.Close {
		t.Fatalf("a connection that isn't kept: %v, %v", res, err)
	}
	if err := UnshareLAN(b.ID); err != nil {
		t.Fatal(err)
	}
	// an open view is told, before the port goes
	if got := lanGet(t, two+"now"); got.status != 404 {
		t.Errorf("the last page is stopped, and its view is answered %d", got.status)
	}
	closed := false
	for end := time.Now().Add(20 * time.Second); !closed && time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		c, err := net.DialTimeout("tcp4", u.Host, time.Second)
		if closed = err != nil; !closed {
			c.Close()
		}
	}
	if !closed {
		t.Error("nothing is shared, and the port is open")
	}
	idle.SetReadDeadline(time.Now().Add(20 * time.Second))
	if _, err := kept.ReadByte(); err != io.EOF && !strings.Contains(fmt.Sprint(err), "reset") {
		t.Errorf("an open connection stays: %v", err)
	}

	// shared again, at the port its links had
	again := lanShared(t, b)
	if v, _ := url.Parse(again); v.Host != u.Host || v.Path == u.Path {
		t.Errorf("shared again at %s, was %s", v.Host, u.Host)
	}
}

// One computer holds a part of the connections there are, whatever it does.
func TestLANConnectionsAreCounted(t *testing.T) {
	sandbox(t)
	onLAN(t)
	link := lanShared(t, lanPublish(t, "Plan", "<!doctype html><p>one"))
	u, _ := url.Parse(link)
	var open []net.Conn
	for range lanConnsEach + 8 {
		c, err := net.Dial("tcp4", u.Host)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		open = append(open, c)
	}
	turned := 0
	for _, c := range open[lanConnsEach:] {
		c.SetReadDeadline(time.Now().Add(4 * time.Second))
		if _, err := c.Read(make([]byte, 1)); err != nil && !os.IsTimeout(err) {
			turned++
		}
	}
	if turned != 8 {
		t.Errorf("of %d connections past %d, %d were turned away", 8, lanConnsEach, turned)
	}
	for _, c := range open {
		c.Close()
	}
	ok := false
	for end := time.Now().Add(20 * time.Second); !ok && time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		ok = lanGet(t, link).status == 200
	}
	if !ok {
		t.Error("with them closed, a guest is still turned away")
	}
}

// This computer's addresses are looked up at every third tick while a page is
// shared. The ticks are on the beat and a look comes a moment after one, so the
// third comes a moment less than three ticks later.
func TestLANAddressesLookedUpEveryThirdTick(t *testing.T) {
	sandbox(t)
	hosts, ports, contained := lanHosts, lanPorts, LANContained
	looks := 0
	lanHosts = func() []netip.Prefix { looks++; return slices.Clone(lanLoop) }
	lanPorts = func(had int) []int { return []int{had, 0, 0} }
	LANContained = func() bool { return false }
	s := &lanServer{}
	t.Cleanup(func() {
		s.close()
		lanUp.Store(nil)
		lanHosts, lanPorts, LANContained = hosts, ports, contained
	})
	if err := ShareLAN(lanPublish(t, "Plan", "<!doctype html><p>one").ID); err != nil {
		t.Fatal(err)
	}
	s.sync()
	if !s.up() {
		t.Fatal("the shared page isn't served")
	}
	late := lanTick / 10 // the look's, after its tick
	for tick, want := range []int{0, 0, 0, 1} {
		looks = 0
		s.looked = time.Now().Add(late - time.Duration(tick)*lanTick)
		if s.sync(); looks != want {
			t.Errorf("%d ticks after a look, the addresses were looked up %d times, want %d", tick, looks, want)
		}
	}
}

// The link opens the page, so it is in no log, whatever happens.
func TestLANLinkIsNotLogged(t *testing.T) {
	sandbox(t)
	var out bytes.Buffer
	log.SetOutput(&out)
	defer log.SetOutput(os.Stderr)
	func() {
		hosts, ports := lanHosts, lanPorts
		defer func() { lanHosts, lanPorts = hosts, ports }()
		lanHosts = func() []netip.Prefix { return slices.Clone(lanLoop) }
		lanPorts = func(had int) []int { return []int{had, 0, 0} }
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() { defer close(done); KeepLAN(ctx) }()
		defer func() { cancel(); <-done }()
		a := lanPublish(t, "Plan", "<!doctype html><p>one")
		link := lanShared(t, a)
		lanGet(t, link)
		lanGet(t, link+"nope")
		lanDo(t, "POST", link+"comments", "{")
		// a fault under way: the server says what it was, not where
		w := httptest.NewRecorder()
		func() {
			defer func() { recover() }()
			(&lanServer{}).ServeHTTP(w, &http.Request{URL: nil, RequestURI: link})
		}()
		u, _ := url.Parse(link)
		c, err := net.Dial("tcp4", u.Host)
		if err == nil {
			fmt.Fprintf(c, "GET %s\r\n\r\n", u.Path)
			io.Copy(io.Discard, c)
			c.Close()
		}
	}()
	b, _ := json.Marshal(out.String())
	if !strings.Contains(out.String(), "couldn't be served") || !strings.Contains(out.String(), "served on port") {
		t.Errorf("the log hasn't what this is about: %s", b)
	}
	if shares, _, err := lanShares(); err != nil || len(shares) != 1 {
		t.Fatal(shares, err)
	} else {
		for _, l := range shares {
			if strings.Contains(out.String(), l.Token) {
				t.Errorf("the log has the link: %s", b)
			}
		}
	}
}
