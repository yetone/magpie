package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/settings"
)

// lanGuard stands before corsGuard, so what it refused went back to a page
// the user listed without the headers that let the page read it: a wrong,
// expired or missing key sent through a tunnel or over https showed as
// "blocked by CORS policy" in Claude for Microsoft 365, never as the key
// it was (#2692). And a preflight it refused (not shared, the allow list, a
// client certificate, a key asked on this computer from Obsidian) said the
// same, whatever the reason. Now a listed page and an app's window
// (appOrigin) read each refusal as every other caller does, through the
// real server's own handler. A page that isn't listed gets what it got: the
// refusal, and no CORS header.
func TestRefusalsReadableByListedPages(t *testing.T) {
	const office, obsidian, evil = "https://pivot.claude.ai", "app://obsidian.md", "https://evil.example"
	tunnel := []string{"X-Forwarded-For", "203.0.113.7"}
	fails := func(t *testing.T, left float64) {
		at := time.Now()
		authThrottle.Lock()
		authThrottle.now = func() time.Time { return at }
		authThrottle.last, authThrottle.tokens = at, left
		authThrottle.Unlock()
	}
	for _, tc := range []struct {
		name string
		set  func(s *settings.Settings)
		key  string // "good" and the like name one made below
		hdr  []string
		peer string // the connection's address, loopback when empty
		host string
		code int
		says string
	}{
		{name: "no key", set: func(s *settings.Settings) { s.LAN = true }, hdr: tunnel, code: 401, says: "gateway key"},
		{name: "no key from the LAN", set: func(s *settings.Settings) { s.LAN = true }, peer: "192.0.2.9:4000", host: "192.0.2.1:3425", code: 401, says: "gateway key"},
		{name: "a wrong key", set: func(s *settings.Settings) { s.Tunnels = true }, key: "mgp-typo-key-9z7q", hdr: tunnel, code: 401, says: "9z7q"},
		{name: "a key turned off", set: func(s *settings.Settings) { s.LAN = true }, key: "off", hdr: tunnel, code: 401, says: "key"},
		{name: "an expired key", set: func(s *settings.Settings) { s.LAN = true }, key: "expired", hdr: tunnel, code: 401, says: "expired"},
		{name: "an expired key here", set: func(s *settings.Settings) {}, key: "expired", code: 401, says: "expired"},
		{name: "too many wrong keys", set: func(s *settings.Settings) { s.LAN = true }, key: "flood", hdr: tunnel, code: 429, says: "too many failed"},
		{name: "not shared", set: func(s *settings.Settings) {}, key: "good", hdr: tunnel, code: 403, says: "Share on local network"},
		{name: "not shared on the LAN", set: func(s *settings.Settings) {}, key: "good", peer: "192.0.2.9:4000", host: "192.0.2.1:3425", code: 403, says: "isn't shared"},
		{name: "magpie web's page port", set: func(s *settings.Settings) {}, key: "good", hdr: []string{PagePortHeader, "1"}, code: 403, says: "page port"},
		{name: "off the allow list", set: func(s *settings.Settings) { s.LAN, s.AllowIPs = true, []string{"10.0.0.0/8"} }, key: "good", peer: "192.0.2.9:4000", host: "192.0.2.1:3425", code: 403, says: "allow list"},
		{name: "no client certificate", set: func(s *settings.Settings) { s.LAN, s.MTLS = true, true }, key: "good", hdr: tunnel, code: 403, says: "client certificate"},
		{name: "a key asked here", set: func(s *settings.Settings) { s.LocalKey = true }, code: 401, says: "Require a key on this computer"},
		{name: "a tunnel that says nothing of itself", set: func(s *settings.Settings) {}, host: "tunnel.example.com", code: 403, says: "web site's name"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fresh(t)
			for _, e := range []string{"MAGPIE_ADDR", "MAGPIE_TRUST_PROXY", "MAGPIE_PUBLIC_URL", AllowIPsEnv} {
				t.Setenv(e, "")
			}
			keys, secrets := newCaller(t, "good", "off")
			if _, err := access.Update("off-key", access.Change{Key: keys[1].ID}); err != nil {
				t.Fatal(err)
			}
			issued, err := access.IssueKey(access.Issue{Name: "Expired", TTL: time.Hour})
			if err != nil {
				t.Fatal(err)
			}
			if tc.key == "expired" {
				was := access.Now
				t.Cleanup(func() { access.Now = was })
				access.Now = func() time.Time { return was().Add(61 * time.Minute) }
			}
			t.Cleanup(resetAuthThrottle)
			key := tc.key
			switch key {
			case "good":
				key = secrets[0]
			case "off":
				key = secrets[1]
			case "expired":
				key = issued.Key
			}
			s := settings.Load()
			s.LAN = false
			tc.set(&s)
			s.CORSOrigins = []string{office}
			if err := settings.Save(s); err != nil {
				t.Fatal(err)
			}
			front := New().Front()
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tc.peer != "" {
					r.RemoteAddr = tc.peer
				}
				front.ServeHTTP(w, r)
			}))
			defer srv.Close()
			do := func(method, origin, key string, hdr ...string) (*http.Response, string) {
				t.Helper()
				fails(t, authFailBurst)
				if key == "flood" {
					fails(t, 0)
				}
				r, err := http.NewRequest(method, srv.URL+"/v1/models", nil)
				if err != nil {
					t.Fatal(err)
				}
				r.Host = tc.host
				r.Header.Set("User-Agent", "Mozilla/5.0")
				if origin != "" {
					r.Header.Set("Origin", origin)
				}
				if key != "" {
					r.Header.Set("x-api-key", key)
				}
				for h := slices.Concat(tc.hdr, hdr); len(h) > 0; h = h[2:] {
					r.Header.Set(h[0], h[1])
				}
				resp, err := srv.Client().Do(r)
				if err != nil {
					t.Fatal(err)
				}
				defer resp.Body.Close()
				b, _ := io.ReadAll(resp.Body)
				return resp, string(b)
			}
			preflight := []string{"Access-Control-Request-Method", "GET", "Access-Control-Request-Headers", "anthropic-version,x-api-key", "Access-Control-Request-Private-Network", "true"}

			for _, origin := range []string{office, obsidian} {
				resp, body := do("OPTIONS", origin, "", preflight...)
				if resp.StatusCode != http.StatusNoContent || body != "" || resp.Header.Get("Access-Control-Allow-Headers") != "anthropic-version, x-api-key" || resp.Header.Get("Access-Control-Allow-Private-Network") != "true" {
					t.Errorf("%s's preflight: %d %v %s", origin, resp.StatusCode, resp.Header, body)
				}
				readOnce(t, origin+"'s preflight", resp.Header, origin)
				resp, body = do("GET", origin, key)
				if resp.StatusCode != tc.code || !strings.Contains(body, tc.says) {
					t.Errorf("%s: %d %s, want %d naming %q", origin, resp.StatusCode, body, tc.code, tc.says)
				}
				if tc.code == 429 && resp.Header.Get("Retry-After") == "" {
					t.Errorf("%s: a 429 with no Retry-After", origin)
				}
				readOnce(t, origin, resp.Header, origin)
			}
			// a page not listed: refused, and told so by no CORS header
			for _, m := range []string{"OPTIONS", "GET"} {
				hdr, k := preflight, ""
				if m == "GET" {
					hdr, k = nil, key
				}
				resp, body := do(m, evil, k, hdr...)
				if resp.StatusCode < 400 {
					t.Errorf("an unlisted page's %s: %d %s", m, resp.StatusCode, body)
				}
				for h := range resp.Header {
					if strings.HasPrefix(h, "Access-Control-") {
						t.Errorf("an unlisted page's %s got %s: %q", m, h, resp.Header[h])
					}
				}
			}
			// nor does a caller that is no page get one
			resp, body := do("GET", "", key)
			if resp.StatusCode != tc.code || resp.Header.Get("Access-Control-Allow-Origin") != "" {
				t.Errorf("no Origin: %d %v %s", resp.StatusCode, resp.Header, body)
			}
		})
	}
}

// A listed page's answered call passes both guards, lanGuard's headers and
// corsGuard's: each comes once, since a browser takes two
// Access-Control-Allow-Origin for none.
func TestListedPageHeadersOnce(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	_, secrets := newCaller(t, "Office")
	s := settings.Load()
	s.CORSOrigins = []string{"https://pivot.claude.ai"}
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(New().Front())
	defer srv.Close()
	for name, hdr := range map[string][]string{"here": nil, "through a tunnel": {"X-Forwarded-For", "203.0.113.7"}} {
		for _, c := range []struct {
			key  string
			code int
		}{{secrets[0], 200}, {"", 401}} {
			r, err := http.NewRequest("GET", srv.URL+"/v1/models", nil)
			if err != nil {
				t.Fatal(err)
			}
			r.Header.Set("Origin", "https://pivot.claude.ai")
			if c.key != "" {
				r.Header.Set("x-api-key", c.key)
			}
			for h := hdr; len(h) > 0; h = h[2:] {
				r.Header.Set(h[0], h[1])
			}
			resp, err := srv.Client().Do(r)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if resp.StatusCode != c.code {
				t.Errorf("%s, keyed %v: %d, want %d", name, c.key != "", resp.StatusCode, c.code)
			}
			readOnce(t, name, resp.Header, "https://pivot.claude.ai")
		}
	}
}

// readOnce: a browser's page at origin may read a reply with h, whose CORS
// headers are each there once.
func readOnce(t *testing.T, what string, h http.Header, origin string) {
	t.Helper()
	if got := h.Values("Access-Control-Allow-Origin"); !slices.Equal(got, []string{origin}) {
		t.Errorf("%s: Access-Control-Allow-Origin %q, want %s once", what, got, origin)
	}
	if got := h.Values("Access-Control-Expose-Headers"); !slices.Equal(got, []string{SessionHeader}) {
		t.Errorf("%s: Access-Control-Expose-Headers %q", what, got)
	}
	n := 0
	for _, v := range h.Values("Vary") {
		if strings.EqualFold(v, "Origin") {
			n++
		}
	}
	if n != 1 {
		t.Errorf("%s: Vary %q, want Origin once", what, h.Values("Vary"))
	}
}
