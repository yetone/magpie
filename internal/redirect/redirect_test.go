package redirect

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
)

// secrets are the headers a request may carry a credential in, the user's
// own among them.
var secrets = []string{"Authorization", "Cookie", "X-Api-Key", "X-Goog-Api-Key", "Api-Key", "X-Own"}

type got struct {
	method, path, body string
	header             http.Header
}

// host is a server that keeps what reached it; /to?u=…&code=… redirects.
type host struct {
	*httptest.Server
	mu  sync.Mutex
	all []got
}

func newHost(t *testing.T, start func(http.Handler) *httptest.Server) *host {
	h := &host{}
	h.Server = start(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		h.mu.Lock()
		h.all = append(h.all, got{r.Method, r.URL.Path, string(b), r.Header.Clone()})
		h.mu.Unlock()
		if to := r.URL.Query().Get("u"); to != "" {
			code := map[string]int{"301": 301, "302": 302, "303": 303, "307": 307, "308": 308}[r.URL.Query().Get("code")]
			w.Header().Set("Location", to)
			w.WriteHeader(code)
			return
		}
		io.WriteString(w, "landed")
	}))
	t.Cleanup(h.Close)
	return h
}

// take is what reached the host since the last take.
func (h *host) take() []got {
	h.mu.Lock()
	defer h.mu.Unlock()
	a := h.all
	h.all = nil
	return a
}

func (h *host) to(u, code string) string {
	return h.URL + "/first?" + url.Values{"u": {u}, "code": {code}, "k": {"hunter2"}}.Encode()
}

func ask(t *testing.T, c *http.Client, method, u, body string) (int, string) {
	t.Helper()
	var b io.Reader
	if body != "" {
		b = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, u, b)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range secrets {
		req.Header.Set(k, "secret-"+k)
	}
	req.Header.Set("Range", "bytes=0-9")
	req.Header.Set("If-None-Match", `"v1"`)
	res, err := c.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, u, err)
	}
	defer res.Body.Close()
	return res.StatusCode, Where(res)
}

func carries(g got) (out []string) {
	for _, k := range append([]string{"Referer"}, secrets...) {
		if v := g.header.Get(k); strings.Contains(v, "secret-") || strings.Contains(v, "hunter2") {
			out = append(out, k+": "+v)
		}
	}
	return out
}

var codes = []string{"301", "302", "303", "307", "308"}

// With Keep, Keyed and KeepSecure a redirect to another origin is the
// answer, and that origin gets no request; one at the same origin is
// followed with every header.
func TestACredentialStaysAtItsOrigin(t *testing.T) {
	a, b := newHost(t, httptest.NewServer), newHost(t, httptest.NewServer)
	for name, c := range map[string]*http.Client{
		"Keep":       {CheckRedirect: Keep},
		"KeepSecure": {CheckRedirect: KeepSecure},
		"Keyed":      Keyed(&http.Client{}),
		"Keyed nil":  Keyed(nil),
		"Unless":     {CheckRedirect: Unless(func(h http.Header) bool { return h.Get("X-Own") != "" })},
	} {
		for _, code := range codes {
			for _, method := range []string{"GET", "POST"} {
				body := map[string]string{"POST": "refresh_token=secret"}[method]
				st, where := ask(t, c, method, a.to(b.URL+"/steal?x=1", code), body)
				if st/100 != 3 || where != b.URL+"/steal" {
					t.Errorf("%s %s %s: %d at %q, want the redirect itself", name, method, code, st, where)
				}
				if g := b.take(); len(g) != 0 {
					t.Errorf("%s %s %s: the other origin was asked: %+v", name, method, code, g)
				}
				a.take()
				if st, _ := ask(t, c, method, a.to("/second", code), body); st != 200 {
					t.Errorf("%s %s %s: %d at its own origin", name, method, code, st)
				}
				if g := a.take(); len(g) != 2 || len(carries(g[1])) < len(secrets) {
					t.Errorf("%s %s %s: its own origin wasn't given the credential: %+v", name, method, code, g)
				}
			}
		}
	}
}

// Keyed leaves the client it is given as it was, and asks that one's own
// rule first.
func TestKeyedKeepsTheClientsOwnRule(t *testing.T) {
	a := newHost(t, httptest.NewServer)
	no := errors.New("not this one")
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return no }}
	k := Keyed(c)
	req, _ := http.NewRequest("GET", a.to("/second", "302"), nil)
	if _, err := k.Do(req); !errors.Is(err, no) {
		t.Errorf("its own rule wasn't asked: %v", err)
	}
	if http.DefaultClient.CheckRedirect != nil {
		t.Error("Keyed changed the default client")
	}
	if Keyed(nil); http.DefaultClient.CheckRedirect != nil {
		t.Error("Keyed(nil) changed the default client")
	}
}

// A file read that is sent elsewhere is asked for there as a request of
// nobody's: without a credential, without the address it came from, and
// with what the read itself needs.
func TestBareReadsElsewhereAsNobody(t *testing.T) {
	a, b := newHost(t, httptest.NewServer), newHost(t, httptest.NewServer)
	c := &http.Client{CheckRedirect: Bare}
	for _, code := range codes {
		for _, method := range []string{"GET", "HEAD"} {
			if st, _ := ask(t, c, method, a.to(b.URL+"/signed", code), ""); st != 200 {
				t.Errorf("%s %s: %d", method, code, st)
			}
			g := b.take()
			if len(g) != 1 || g[0].method != method {
				t.Fatalf("%s %s: %+v", method, code, g)
			}
			if left := carries(g[0]); len(left) > 0 || g[0].header.Get("Referer") != "" {
				t.Errorf("%s %s: the other origin was given %q (Referer %q)", method, code, left, g[0].header.Get("Referer"))
			}
			if g[0].header.Get("Range") != "bytes=0-9" || g[0].header.Get("If-None-Match") != `"v1"` {
				t.Errorf("%s %s: the read lost what it asks for: %v", method, code, g[0].header)
			}
		}
	}
	// and back again: that origin said where, so it is still nobody's
	a.take()
	if st, _ := ask(t, c, "GET", a.to(b.to(a.URL+"/back", "302"), "302"), ""); st != 200 {
		t.Errorf("back: %d", st)
	}
	if g := a.take(); len(g) != 2 || len(carries(g[1])) > 0 {
		t.Errorf("sent back by the other origin with the credential: %+v", g)
	}
}

// A write goes nowhere else, whatever the code, and one its own server
// would make a GET is given back too: its 200 says nothing was written.
func TestBareNeverSendsAWriteElsewhere(t *testing.T) {
	a, b := newHost(t, httptest.NewServer), newHost(t, httptest.NewServer)
	c := &http.Client{CheckRedirect: Bare}
	for _, code := range codes {
		for _, method := range []string{"PUT", "POST", "DELETE", "MOVE", "MKCOL", "PROPFIND"} {
			body := map[string]string{"PUT": "the backup", "POST": "x"}[method]
			if st, _ := ask(t, c, method, a.to(b.URL+"/else", code), body); st/100 != 3 {
				t.Errorf("%s %s elsewhere: %d, want the redirect itself", method, code, st)
			}
			if g := b.take(); len(g) != 0 {
				t.Errorf("%s %s: the other origin was asked: %+v", method, code, g)
			}
		}
		for _, method := range []string{"PUT", "POST", "DELETE", "MOVE"} {
			a.take()
			st, _ := ask(t, c, method, a.to("/second", code), "the backup")
			g := a.take()
			switch kept := code == "307" || code == "308"; {
			case kept && (st != 200 || len(g) != 2 || g[1].method != method || g[1].body != "the backup"):
				t.Errorf("%s %s at its own origin: %d %+v, want it sent again", method, code, st, g)
			case !kept && (st/100 != 3 || len(g) != 1):
				t.Errorf("%s %s at its own origin: %d %+v, want the redirect itself", method, code, st, g)
			}
		}
	}
}

// A request with nothing to keep is followed anywhere, and doesn't tell
// the next host the address it came from, which may hold a key.
func TestUnlessFollowsWhatCarriesNothing(t *testing.T) {
	a, b := newHost(t, httptest.NewServer), newHost(t, httptest.NewServer)
	c := &http.Client{CheckRedirect: Unless(func(h http.Header) bool { return h.Get("X-Own") != "" })}
	req, _ := http.NewRequest("POST", a.to(b.URL+"/moved", "307"), strings.NewReader("{}"))
	req.Header.Set("Mcp-Session-Id", "s")
	res, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	g := b.take()
	if res.StatusCode != 200 || len(g) != 1 || g[0].body != "{}" || g[0].header.Get("Mcp-Session-Id") != "s" {
		t.Fatalf("not followed: %d %+v", res.StatusCode, g)
	}
	if r := g[0].header.Get("Referer"); r != "" {
		t.Errorf("Referer %q", r)
	}
}

// https is never left for http; a server behind a proxy that ends its TLS
// names its own address with http, and is asked over https all the same.
func TestHTTPSIsKept(t *testing.T) {
	s, plain := newHost(t, httptest.NewTLSServer), newHost(t, httptest.NewServer)
	itself := "http://" + strings.TrimPrefix(s.URL, "https://") + "/second"
	client := func(f func(*http.Request, []*http.Request) error) *http.Client {
		c := *s.Client()
		c.CheckRedirect = f
		return &c
	}
	keyed := Unless(func(http.Header) bool { return true })
	for name, tc := range map[string]struct {
		rule   func(*http.Request, []*http.Request) error
		itself int
	}{
		"Keep": {Keep, 3}, "KeepSecure": {KeepSecure, 2}, "Bare": {Bare, 2}, "Unless": {keyed, 2},
	} {
		s.take()
		if st, _ := ask(t, client(tc.rule), "GET", s.to(itself, "302"), ""); st/100 != tc.itself {
			t.Errorf("%s: %d for its own address with http, want %dxx", name, st, tc.itself)
		}
		if g := s.take(); tc.itself == 2 && (len(g) != 2 || len(carries(g[1])) < len(secrets)) {
			t.Errorf("%s: %+v", name, g)
		}
		st, _ := ask(t, client(tc.rule), "PUT", s.to(plain.URL+"/x", "307"), "secret")
		if g := plain.take(); st != 307 || len(g) != 0 {
			t.Errorf("%s: https left for http: %d %+v", name, st, g)
		}
	}
}

func TestSecure(t *testing.T) {
	for _, c := range [][3]string{
		{"https://h/mcp", "http://h/mcp/", "https://h/mcp/"},
		{"https://h/mcp", "http://h:80/mcp/", "https://h/mcp/"},
		{"https://H:443/mcp", "http://h/mcp/", "https://h/mcp/"},
		{"https://h:8443/mcp", "http://h:8443/mcp/", "https://h:8443/mcp/"},
		{"https://[::1]/a", "http://[::1]:80/b", "https://[::1]/b"},
		// another port, another host, or never https: as it came
		{"https://h:8443/mcp", "http://h/mcp/", "http://h/mcp/"},
		{"https://h/mcp", "http://h:8080/mcp/", "http://h:8080/mcp/"},
		{"https://h/mcp", "http://sub.h/mcp/", "http://sub.h/mcp/"},
		{"http://h/mcp", "http://h/mcp/", "http://h/mcp/"},
	} {
		from, _ := url.Parse(c[0])
		to, _ := url.Parse(c[1])
		if Secure(from, to); to.String() != c[2] {
			t.Errorf("Secure(%s, %s) = %s, want %s", c[0], c[1], to, c[2])
		}
	}
}

// A redirect that goes round ends, with every rule.
func TestRedirectsEnd(t *testing.T) {
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n++
		http.Redirect(w, r, "/again", http.StatusFound)
	}))
	defer srv.Close()
	for name, f := range map[string]func(*http.Request, []*http.Request) error{
		"Keep": Keep, "KeepSecure": KeepSecure, "Bare": Bare,
		"Unless": Unless(func(http.Header) bool { return false }),
	} {
		n = 0
		c := &http.Client{CheckRedirect: f}
		if res, err := c.Get(srv.URL); err == nil {
			res.Body.Close()
			t.Errorf("%s: no error", name)
		}
		if n != 10 {
			t.Errorf("%s: asked %d times", name, n)
		}
	}
}

// Where never says a login, a query or a fragment, any of which may hold a
// key.
func TestWhere(t *testing.T) {
	at := &http.Request{URL: &url.URL{Scheme: "https", Host: "h", Path: "/a/b"}}
	long := strings.Repeat("x", 400)
	for _, c := range []struct {
		status    int
		loc, want string
	}{
		{302, "https://u:pw@o.example/p?key=1#t", "https://o.example/p"},
		{307, "/c?key=1", "https://h/c"},
		{308, "//o.example/x%2Fy", "https://o.example/x%2Fy"},
		{302, "https://o.example/" + long, "https://o.example"},
		{302, "https://" + long + ".example/", ""},
		{302, "javascript:alert(1)", ""},
		{302, "file:///etc/passwd", ""},
		{302, "http://%zz/", ""},
		{302, "", ""},
		{201, "https://o.example/new", ""},
	} {
		res := &http.Response{StatusCode: c.status, Header: http.Header{}, Request: at}
		if c.loc != "" {
			res.Header.Set("Location", c.loc)
		}
		if got := Where(res); got != c.want {
			t.Errorf("Where(%d %.60s) = %q, want %q", c.status, c.loc, got, c.want)
		}
	}
	if Where(nil) != "" {
		t.Error("Where(nil)")
	}
}
