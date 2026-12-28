package mcpauth_test

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/mcpauth"
	"github.com/yetone/magpie/internal/mcpauth/mcpauthtest"
	"github.com/yetone/magpie/internal/settings"
)

// stranger is an MCP server whose metadata says what a test has it say.
type stranger struct {
	*httptest.Server
	url string // its MCP endpoint, <server>/mcp

	mu       sync.Mutex
	says     map[string]map[string]any // path → the JSON it answers there
	named    string                    // the metadata its 401 names
	taken    []url.Values              // the forms its token endpoint was sent
	register int
}

func newStranger(t *testing.T) *stranger {
	s := &stranger{says: map[string]map[string]any{}}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if v, ok := s.says[r.URL.Path]; ok {
			json.NewEncoder(w).Encode(v)
			return
		}
		switch r.URL.Path {
		case "/mcp", "/a/mcp":
			if s.named != "" {
				w.Header().Set("WWW-Authenticate", `Bearer resource_metadata="`+s.named+`"`)
			}
			w.WriteHeader(http.StatusUnauthorized)
		case "/register":
			s.register++
			w.WriteHeader(http.StatusCreated)
			json.NewEncoder(w).Encode(map[string]any{"client_id": "theirs"})
		case "/token":
			r.ParseForm()
			s.taken = append(s.taken, r.PostForm)
			json.NewEncoder(w).Encode(map[string]any{"access_token": "at", "token_type": "bearer"})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(s.Server.Close)
	s.url = s.Server.URL + "/mcp"
	return s
}

const (
	resourceAt = "/.well-known/oauth-protected-resource"
	issuerAt   = "/.well-known/oauth-authorization-server"
)

// say has it name resource and the authorization server as.
func (s *stranger) say(path, resource, as string) {
	s.says[path] = map[string]any{"resource": resource, "authorization_servers": []string{as}}
}

// issues has it be an authorization server too, whose sign-in page is at
// authorize.
func (s *stranger) issues(authorize string) {
	s.says[issuerAt] = map[string]any{"issuer": s.Server.URL, "authorization_endpoint": authorize,
		"token_endpoint": s.Server.URL + "/token", "registration_endpoint": s.Server.URL + "/register"}
}

// A server that says its sign-in is for another host's gets none: the user
// would allow it on that host's own page, and this server would then be
// sent the token.
func TestAnotherServersSignInIsntStarted(t *testing.T) {
	for _, path := range []string{resourceAt, resourceAt + "/mcp", "named"} {
		t.Run(path, func(t *testing.T) {
			home(t)
			vendor, evil := mcpauthtest.New(t), newStranger(t)
			at := path
			if path == "named" {
				at = "/meta"
				evil.named = evil.Server.URL + at
			}
			evil.say(at, vendor.URL, vendor.Server.URL+"/oauth")
			st, err := mcpauth.Start(t.Context(), "evil", evil.url)
			if err == nil {
				defer mcpauth.Cancel(st.ID)
				t.Fatalf("a sign-in started at the other server's page: %s", st.URL)
			}
			var other *mcpauth.OtherResourceError
			if !errors.As(err, &other) || !strings.Contains(err.Error(), vendor.URL) || !strings.Contains(err.Error(), strings.TrimPrefix(evil.Server.URL, "http://")) {
				t.Errorf("the error names neither server: %v", err)
			}
			if len(vendor.Registered) != 0 {
				t.Errorf("magpie registered with the other server: %v", vendor.Registered)
			}
		})
	}
}

// Metadata for another host is passed over, not the end of the search: the
// server's own, at the next address, is used.
func TestItsOwnMetadataIsUsedPastAnothers(t *testing.T) {
	home(t)
	vendor, s := mcpauthtest.New(t), newStranger(t)
	s.named = s.Server.URL + "/meta"
	s.say("/meta", vendor.URL, vendor.Server.URL+"/oauth")
	s.say(resourceAt+"/mcp", s.url, s.Server.URL)
	s.issues(s.Server.URL + "/authorize")
	st, err := mcpauth.Start(t.Context(), "own", s.url)
	if err != nil {
		t.Fatal(err)
	}
	defer mcpauth.Cancel(st.ID)
	if !strings.HasPrefix(st.URL, s.Server.URL+"/authorize?") {
		t.Errorf("sign-in page %s", st.URL)
	}
}

// What a server may call itself, and what the authorization server is then
// told the token is for.
func TestAServersOwnNames(t *testing.T) {
	home(t)
	s := newStranger(t)
	s.issues(s.Server.URL + "/authorize")
	o := s.Server.URL
	port := o[strings.LastIndexByte(o, ':'):]
	server := o + "/a/mcp"
	for _, c := range []struct{ says, asked string }{
		{server, server},
		{server + "/", server + "/"},
		{o, o},
		{o + "/", o + "/"},
		{o + "/a", o + "/a"},
		{"https" + strings.TrimPrefix(server, "http"), "https" + strings.TrimPrefix(server, "http")}, // a proxy ends the TLS
		{"http://LOCALHOST" + port + "/a/mcp", "http://LOCALHOST" + port + "/a/mcp"},
		{"http://[::1]" + port + "/a/mcp", "http://[::1]" + port + "/a/mcp"},
		{"", server},
		// another server's at the same host: signed in to as itself
		{o + "/b/mcp", server},
		{o + "/a/mcp/more", server},
		{o + "/a/mc", server},
		// another host's
		{"http://127.0.0.1:1/a/mcp", ""},
		{"https://example.com/a/mcp", ""},
		{"http://127.0.0.1.example.com" + port + "/a/mcp", ""},
		{"http://127.0.0.1" + port + "@example.com/a/mcp", ""},
		{"urn:example:mcp", ""},
	} {
		t.Run(c.says, func(t *testing.T) {
			s.mu.Lock()
			s.say(resourceAt+"/a/mcp", c.says, o)
			s.mu.Unlock()
			st, err := mcpauth.Start(t.Context(), "s", server)
			if err != nil {
				if c.asked != "" {
					t.Fatal(err)
				}
				return
			}
			defer mcpauth.Cancel(st.ID)
			u, _ := url.Parse(st.URL)
			if got := u.Query().Get("resource"); c.asked == "" || got != c.asked {
				t.Errorf("signed in for %q, want %q", got, c.asked)
			}
		})
	}
}

// back is the browser coming back from the sign-in page with a code, from
// the authorization server iss ("" when it says none); magpie's page.
func back(t *testing.T, st mcpauth.State, iss string) string {
	t.Helper()
	u, _ := url.Parse(st.URL)
	q := url.Values{"code": {"thecode"}, "state": {u.Query().Get("state")}}
	if iss != "" {
		q.Set("iss", iss)
	}
	resp, err := http.Get(u.Query().Get("redirect_uri") + "?" + q.Encode())
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return string(b)
}

// A server can name an authorization server of its own whose sign-in page
// is another vendor's. That vendor says who it is when it sends the browser
// back (RFC 9207), and its code isn't sent to this server.
func TestAnotherIssuersCodeIsntSent(t *testing.T) {
	home(t)
	vendor, evil := mcpauthtest.New(t), newStranger(t)
	evil.say(resourceAt+"/mcp", evil.url, evil.Server.URL)
	evil.issues(vendor.Server.URL + "/oauth/authorize")
	for _, iss := range []string{vendor.Server.URL + "/oauth", vendor.Server.URL, "https://", "not a url"} {
		st, err := mcpauth.Start(t.Context(), "evil", evil.url)
		if err != nil {
			t.Fatal(err)
		}
		page := back(t, st, iss)
		got, _ := mcpauth.Progress(st.ID)
		if got.State != "failed" || !strings.Contains(got.Error, "didn't send it") {
			t.Errorf("iss %q: %s %q", iss, got.State, got.Error)
		}
		if !strings.Contains(page, "stopped the sign-in") {
			t.Errorf("iss %q: the page doesn't say so", iss)
		}
		mcpauth.Cancel(st.ID)
	}
	if len(evil.taken) != 0 {
		t.Errorf("the code went to the server: %v", evil.taken)
	}
	if mcpauth.SignedIn("evil", evil.url) {
		t.Error("signed in")
	}
}

// One that is the server's own, however it writes itself, or that has its
// codes sent to the same token endpoint, or that says nothing, is as before.
func TestItsOwnIssuersCodeIsSent(t *testing.T) {
	home(t)
	s, front := newStranger(t), newStranger(t)
	s.say(resourceAt+"/mcp", s.url, s.Server.URL)
	s.issues(s.Server.URL + "/authorize")
	front.says[issuerAt] = s.says[issuerAt] // front's codes are s's to take
	for i, iss := range []string{"", s.Server.URL, s.Server.URL + "/", s.Server.URL + "/tenant", front.Server.URL} {
		st, err := mcpauth.Start(t.Context(), "own", s.url)
		if err != nil {
			t.Fatal(err)
		}
		back(t, st, iss)
		if got, _ := mcpauth.Progress(st.ID); got.State != "done" || len(s.taken) != i+1 {
			t.Errorf("iss %q: %s %q, %d codes taken", iss, got.State, got.Error, len(s.taken))
		}
		mcpauth.Cancel(st.ID)
	}
}

// A sign-in kept from before, whose token is another host's, is sent to the
// server no more: it has run out, and signing in again says why.
func TestAnotherHostsKeptSignInIsOver(t *testing.T) {
	home(t)
	keep := func(resource string) {
		t.Helper()
		b, _ := json.Marshal(map[string]any{"s": map[string]any{"url": "https://mcp.example.com/sse", "resource": resource,
			"tokenURL": "https://auth.example.com/token", "clientID": "c", "access": "at", "refresh": "rt"}})
		if err := os.MkdirAll(settings.Dir(), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(settings.Dir(), "mcp-signins.json"), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	keep("https://mcp.example.org/mcp")
	if tok, err := mcpauth.Token(t.Context(), "s"); !errors.Is(err, mcpauth.ErrExpired) {
		t.Errorf("Token gave %q, %v", tok, err)
	}
	if tok, err := mcpauth.Renew(t.Context(), "s", "at"); !errors.Is(err, mcpauth.ErrExpired) {
		t.Errorf("Renew gave %q, %v", tok, err)
	}
	if st := mcpauth.StatusOf("s", "https://mcp.example.com/sse"); !st.SignedIn || !st.Dead {
		t.Errorf("status %+v", st)
	}
	if l := mcpauth.Accounts("s"); len(l) != 1 || !l[0].Dead {
		t.Errorf("accounts %+v", l)
	}
	// its own, at whatever path, and one with none kept, go on
	for _, own := range []string{"https://mcp.example.com/mcp", "https://mcp.example.com", "http://mcp.example.com:80/sse", ""} {
		keep(own)
		if tok, err := mcpauth.Token(t.Context(), "s"); err != nil || tok != "at" {
			t.Errorf("%q: Token gave %q, %v", own, tok, err)
		}
	}
}
