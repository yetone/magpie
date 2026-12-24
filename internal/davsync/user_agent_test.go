package davsync

import (
	"context"
	"crypto/md5"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// appOnly is a server that takes requests only from the app the key was
// made for, by its User-Agent, as 中科院数据胶囊 does (#11241): every other
// is answered 401 AccessDenied. seen is what each request came with.
type appOnly struct {
	app  string // "" takes every request
	next http.Handler

	mu      sync.Mutex
	seen    []http.Header
	methods []string
}

func (a *appOnly) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	a.seen, a.methods = append(a.seen, r.Header.Clone()), append(a.methods, r.Method)
	a.mu.Unlock()
	if a.app != "" && !strings.Contains(strings.ToLower(r.UserAgent()), a.app) {
		io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "application/xml")
		w.WriteHeader(http.StatusUnauthorized)
		if r.Method != http.MethodHead {
			io.WriteString(w, `<?xml version="1.0" encoding="UTF-8"?><Error><Code>AccessDenied</Code><Message>Access Denied.</Message></Error>`)
		}
		return
	}
	a.next.ServeHTTP(w, r)
}

func appOnlyS3(t *testing.T, app string) (*appOnly, *fakeS3, *httptest.Server) {
	f, srv := newFakeS3(t)
	a := &appOnly{app: app, next: f}
	srv.Config.Handler = a
	return a, f, srv
}

// Each request that reaches the bucket — the backup's read, conditional
// and not, its writes, conditional and not, the HEAD where those are
// refused, usage's listing, reads, writes and removals, and the archive's —
// goes with the User-Agent set, and is refused by such a server without.
func TestS3UserAgentOnEveryRoute(t *testing.T) {
	ctx := context.Background()
	routes := []struct {
		name, method string
		noCond       bool
		do           func(s *s3, b *Bucket) error
	}{
		{"read", "GET", false, func(s *s3, b *Bucket) error { _, _, err := s.get(ctx, version{}); return err }},
		{"read if changed", "GET", false, func(s *s3, b *Bucket) error {
			_, _, err := s.get(ctx, version{ETag: `"other"`})
			return err
		}},
		{"first write", "PUT", false, func(s *s3, b *Bucket) error {
			if _, err := s.put(ctx, []byte("x"), ""); !errors.Is(err, errChanged) {
				return fmt.Errorf("over one there: %w", err)
			}
			return nil
		}},
		{"write over", "PUT", false, func(s *s3, b *Bucket) error {
			if _, err := s.put(ctx, []byte("x"), `"stale"`); !errors.Is(err, errChanged) {
				return fmt.Errorf("over a version since changed: %w", err)
			}
			return nil
		}},
		{"look before a plain write", "HEAD", false, func(s *s3, b *Bucket) error {
			_, there, err := s.head(ctx)
			if err == nil && !there {
				return errors.New("nothing there")
			}
			return err
		}},
		{"plain write", "PUT", true, func(s *s3, b *Bucket) error {
			etag, _, err := s.head(ctx)
			if err != nil {
				return err
			}
			_, err = s.put(ctx, []byte("y"), etag)
			return err
		}},
		{"usage listed", "GET", false, func(s *s3, b *Bucket) error { _, err := s.list(ctx); return err }},
		{"usage written", "PUT", false, func(s *s3, b *Bucket) error { return s.write(ctx, "a.day", []byte("x")) }},
		{"usage read", "GET", false, func(s *s3, b *Bucket) error { _, err := s.read(ctx, "kept.day"); return err }},
		{"usage removed", "DELETE", false, func(s *s3, b *Bucket) error {
			if err := s.remove(ctx, "kept.day"); err != nil {
				return err
			}
			there, err := s.list(ctx) // a removal refused isn't said
			if _, ok := there["kept.day"]; ok {
				return errors.New("still there")
			}
			return err
		}},
		{"archive written", "PUT", false, func(s *s3, b *Bucket) error { return b.Put(ctx, "archive/a", []byte("x")) }},
		{"archive read", "GET", false, func(s *s3, b *Bucket) error { _, err := b.Get(ctx, "archive/kept"); return err }},
		{"archive opened", "GET", false, func(s *s3, b *Bucket) error {
			r, _, err := b.Open(ctx, "archive/kept")
			if err == nil {
				r.Close()
			}
			return err
		}},
		{"archive listed", "GET", false, func(s *s3, b *Bucket) error {
			return b.Each(ctx, "archive/", func(string, int64) {})
		}},
		{"archive removed", "DELETE", false, func(s *s3, b *Bucket) error { return b.Delete(ctx, "archive/kept") }},
	}
	for _, r := range routes {
		for _, ua := range []string{"", "rclone/v1.71.0"} {
			t.Run(fmt.Sprintf("%s/%q", r.name, ua), func(t *testing.T) {
				newComputer(t).use(t)
				a, f, srv := appOnlyS3(t, "rclone")
				f.noCond = r.noCond
				for _, k := range []string{"magpie.magpie-backup", "usage/kept.day", "archive/kept"} {
					f.store("team x+y/magpie/"+k, []byte("there"))
				}
				c := f.config(srv)
				c.UserAgent = ua
				if err := Configure(c); err != nil {
					t.Fatal(err)
				}
				s, err := newS3(c)
				if err != nil {
					t.Fatal(err)
				}
				b, ok := SyncBucket() // from what Configure saved
				if !ok {
					t.Fatal("no bucket")
				}
				err = r.do(s, b)
				if ua == "" {
					if err == nil || !strings.Contains(err.Error(), "HTTP 401") {
						t.Fatalf("without a User-Agent: %v", err)
					}
					return
				}
				if err != nil {
					t.Fatal(err)
				}
				if !slices.Contains(a.methods, r.method) {
					t.Fatalf("no %s among %v", r.method, a.methods)
				}
				for i, h := range a.seen {
					if got := h.Values("User-Agent"); !slices.Equal(got, []string{ua}) {
						t.Errorf("%s went with User-Agent %q", a.methods[i], got)
					}
					// a proxy on the way may write its own: never signed
					if strings.Contains(strings.ToLower(h.Get("Authorization")), "user-agent") {
						t.Errorf("the User-Agent is signed: %s", h.Get("Authorization"))
					}
				}
			})
		}
	}
}

// A whole sync through such a bucket, usage shared.
func TestSyncWithAUserAgent(t *testing.T) {
	old := usageEvery
	usageEvery = 0
	t.Cleanup(func() { usageEvery = old })
	_, f, srv := appOnlyS3(t, "rclone")
	newComputer(t).use(t)
	c := f.config(srv)
	c.Usage = true
	if err := Configure(c); err != nil {
		t.Fatal(err)
	}
	if err := SyncNow(context.Background()); err == nil || !strings.Contains(err.Error(), "refused the access key ID or secret (HTTP 401 AccessDenied)") {
		t.Fatalf("without a User-Agent: %v", err)
	}
	c.UserAgent = " rclone/v1.71.0 "
	if err := Configure(c); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := SyncNow(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if v := Status(); v.Error != "" || v.UsageError != "" || v.UserAgent != "rclone/v1.71.0" {
		t.Fatalf("after: %+v", v)
	}
	if f.stored("team x+y/magpie/") == 0 {
		t.Fatal("nothing in the bucket")
	}
}

// With no User-Agent the requests are those of before: Go's own, and with
// one nothing else of them differs, the signature least of all.
func TestS3NoUserAgentChangesNothing(t *testing.T) {
	ctx := context.Background()
	a, f, srv := appOnlyS3(t, "")
	at := time.Now()
	run := func(ua string) []http.Header {
		a.mu.Lock()
		a.seen = nil
		a.mu.Unlock()
		f.mu.Lock()
		f.objects, f.etags = map[string][]byte{}, map[string]string{}
		f.mu.Unlock()
		c := f.config(srv)
		c.UserAgent = ua
		s, err := newS3(c)
		if err != nil {
			t.Fatal(err)
		}
		s.now = func() time.Time { return at }
		if ua == "" && s.client.Transport != syncClient.Transport {
			t.Fatalf("another transport with none set: %T", s.client.Transport)
		}
		if _, err := s.put(ctx, []byte("one"), ""); err != nil {
			t.Fatal(err)
		}
		_, v, err := s.get(ctx, version{})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.put(ctx, []byte("two"), v.ETag); err != nil {
			t.Fatal(err)
		}
		if _, _, err := s.head(ctx); err != nil {
			t.Fatal(err)
		}
		if err := s.write(ctx, "a.day", []byte("x")); err != nil {
			t.Fatal(err)
		}
		if _, err := s.list(ctx); err != nil {
			t.Fatal(err)
		}
		if err := s.remove(ctx, "a.day"); err != nil {
			t.Fatal(err)
		}
		return a.seen
	}
	without, with := run(""), run("rclone/v1.71.0")
	if len(without) != len(with) || len(without) < 7 {
		t.Fatalf("%d requests without, %d with", len(without), len(with))
	}
	for i := range without {
		if ua := without[i].Get("User-Agent"); ua != "Go-http-client/1.1" {
			t.Errorf("request %d without one: %q", i, ua)
		}
		h := without[i].Clone()
		h.Set("User-Agent", "rclone/v1.71.0")
		if !maps.EqualFunc(h, with[i], slices.Equal) {
			t.Errorf("request %d differs in more than the User-Agent:\n%v\n%v", i, h, with[i])
		}
	}
}

// WebDAV the same: a password made for one app, on every request a sync
// makes — MKCOL, PUT, HEAD, MOVE, GET, PROPFIND, DELETE — and on the one
// Digest signs and sends again.
func TestDAVUserAgentOnEveryRoute(t *testing.T) {
	old := usageEvery
	usageEvery = 0
	t.Cleanup(func() { usageEvery = old })
	fake := &usageDAV{fakeDAV: &fakeDAV{files: map[string][]byte{}, etags: map[string]string{}, dirs: map[string]bool{"/dav": true}, move: true}}
	a := &appOnly{app: "zotero", next: fake}
	srv := httptest.NewServer(a)
	defer srv.Close()
	ctx := context.Background()
	newComputer(t).use(t)
	c := Config{URL: srv.URL + "/dav/", User: "me", Password: "pw", Passphrase: "correct horse", Keys: true, Agents: true, Usage: true}
	if err := Configure(c); err != nil {
		t.Fatal(err)
	}
	if err := SyncNow(ctx); !errors.Is(err, errLogin) {
		t.Fatalf("without a User-Agent: %v", err)
	}
	if ua := a.seen[0].Get("User-Agent"); ua != "Go-http-client/1.1" {
		t.Fatalf("without one: %q", ua)
	}
	a.seen, a.methods = nil, nil
	c.UserAgent = "Zotero/8.0"
	if err := Configure(c); err != nil {
		t.Fatal(err)
	}
	for i := range 3 { // the later ones over the file there, moved into place
		provider.Save(provider.Provider{ID: fmt.Sprint("p", i), Name: "P", Chat: "https://api.example.com/v1", Key: "k"})
		if err := SyncNow(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if v := Status(); v.Error != "" || v.UsageError != "" || v.UserAgent != "Zotero/8.0" {
		t.Fatalf("after: %+v", v)
	}
	d, err := newDAV(c)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.write(ctx, "a.day", []byte("x")); err != nil {
		t.Fatal(err)
	}
	if err := d.remove(ctx, "a.day"); err != nil {
		t.Fatal(err)
	}
	for _, m := range []string{"MKCOL", "PUT", "HEAD", "MOVE", "GET", "PROPFIND", "DELETE"} {
		if !slices.Contains(a.methods, m) {
			t.Errorf("no %s among %v", m, a.methods)
		}
	}
	for i, h := range a.seen {
		if ua := h.Get("User-Agent"); ua != "Zotero/8.0" {
			t.Errorf("%s went with User-Agent %q", a.methods[i], ua)
		}
	}
}

func TestDigestUserAgent(t *testing.T) {
	f := &fakeDigest{alg: "MD5", newHash: md5.New, seenNC: map[string]bool{}}
	a := &appOnly{next: f}
	srv := httptest.NewServer(a)
	defer srv.Close()
	d, err := newDAV(Config{URL: srv.URL, User: "me", Password: "pw", UserAgent: "Zotero/8.0"})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := d.get(context.Background(), version{}); err != nil {
		t.Fatal(err)
	}
	if f.digested == 0 || len(a.seen) < 2 {
		t.Fatalf("no Digest answer: %d requests", len(a.seen))
	}
	for i, h := range a.seen {
		if ua := h.Get("User-Agent"); ua != "Zotero/8.0" {
			t.Errorf("request %d went with User-Agent %q", i, ua)
		}
	}
}

// What can't be a header is refused where the setup is saved, and nothing
// is asked of the server.
func TestUserAgentRefused(t *testing.T) {
	newComputer(t).use(t)
	for _, base := range []Config{
		{URL: "s3://bkt", Endpoint: "https://s3.example.com", User: "AKID", Password: "s", Passphrase: "correct horse"},
		{URL: "https://dav.example.com/dav/", User: "me", Password: "pw", Passphrase: "correct horse"},
	} {
		for _, ua := range []string{"rclone\r\nX-Evil: 1", "rclone\n", "rclone\tv1", "rclone\x00", "rclone\x7f", "rclone\u0085x"} {
			c := base
			c.UserAgent = ua
			if err := Configure(c); err == nil || !strings.Contains(err.Error(), "can't have a line break or a control character") {
				t.Errorf("%s %q: %v", c.Kind(), ua, err)
			}
			if _, err := os.Stat(path("sync.json")); !os.IsNotExist(err) {
				t.Fatalf("%s %q was saved", c.Kind(), ua)
			}
		}
		c := base
		c.UserAgent = "   "
		if err := Configure(c); err != nil {
			t.Fatal(err)
		}
		if c, _ := Load(); c.UserAgent != "" {
			t.Errorf("spaces alone kept: %q", c.UserAgent)
		}
		Off()
	}
}

// The setting stays with its server: when sync moves to another and back,
// in the page's view, and in the setup copied to another computer. One
// that has no use for it doesn't keep it.
func TestUserAgentKept(t *testing.T) {
	newComputer(t).use(t)
	bucket := Config{URL: "s3://bkt/p", Endpoint: "https://s3.example.com", User: "AKID", Password: "secret", Passphrase: "correct horse", UserAgent: "rclone/v1.71.0"}
	folder := Config{URL: "https://dav.example.com/dav/", User: "me", Password: "pw", UserAgent: "Zotero/8.0"}
	if err := Configure(bucket); err != nil {
		t.Fatal(err)
	}
	text, err := SetupText()
	if err != nil {
		t.Fatal(err)
	}
	if s, err := OpenSetupText(text, "correct horse"); err != nil || s.UserAgent != "rclone/v1.71.0" {
		t.Fatalf("copied: %+v %v", s, err)
	}
	if err := Configure(folder); err != nil {
		t.Fatal(err)
	}
	c, _ := Load()
	if o, ok := c.Kept("s3"); c.UserAgent != "Zotero/8.0" || !ok || o.UserAgent != "rclone/v1.71.0" || o.config().UserAgent != "rclone/v1.71.0" {
		t.Fatalf("to WebDAV: %+v", c)
	}
	if v := Status(); v.UserAgent != "Zotero/8.0" || v.Other == nil || v.Other.UserAgent != "rclone/v1.71.0" {
		t.Fatalf("its view: %+v", v)
	}
	if err := Configure(Config{URL: "github://me/backup", Password: "github_pat_1", UserAgent: "rclone/v1.71.0"}); err != nil {
		t.Fatal(err)
	}
	c, _ = Load()
	v := Status()
	if c.UserAgent != "" || v.UserAgent != "" || v.Servers["s3"].UserAgent != "rclone/v1.71.0" || v.Servers["webdav"].UserAgent != "Zotero/8.0" {
		t.Fatalf("to GitHub: %+v %+v", c, v.Servers)
	}
}

// toHost sends every request for a host to a test server, the request's
// own Host kept.
type toHost struct {
	next   http.RoundTripper
	target *url.URL
}

func (t toHost) RoundTrip(r *http.Request) (*http.Response, error) {
	c := r.Clone(r.Context())
	if c.Host == "" {
		c.Host = r.URL.Host
	}
	c.URL.Scheme, c.URL.Host = t.target.Scheme, t.target.Host
	return t.next.RoundTrip(c)
}

// cstcloud.cn's 401 and 403 say where the app's name goes, as long as none
// is there; every other server's are as before, and so is a refusal that
// names the key, the signature or the clock.
func TestAppBoundRefusal(t *testing.T) {
	status, code := 0, ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		if code != "" && r.Method != http.MethodHead {
			fmt.Fprintf(w, `<Error><Code>%s</Code></Error>`, code)
		}
	}))
	defer srv.Close()
	target, _ := url.Parse(srv.URL)
	old := syncClient
	syncClient = &http.Client{Transport: toHost{old.Transport, target}}
	t.Cleanup(func() { syncClient = old })
	ctx := context.Background()

	const key, sig = "refused the access key ID or secret", "clock"
	for _, c := range []struct {
		endpoint, ua string
		status       int
		code, want   string
	}{
		{"https://s3.cstcloud.cn", "", 401, "AccessDenied", errKeyApp.Error()},
		{"https://s3.cstcloud.cn", "", 403, "AccessDenied", errKeyApp.Error()},
		{"https://S3.CSTCloud.cn:443", "", 401, "", errKeyApp.Error()},
		{"cstcloud.cn", "", 401, "", errKeyApp.Error()},
		{"https://s3.cstcloud.cn", "", 403, "InvalidAccessKeyId", key},
		{"https://s3.cstcloud.cn", "", 403, "SignatureDoesNotMatch", key},
		{"https://s3.cstcloud.cn", "", 403, "RequestTimeTooSkewed", sig},
		{"https://s3.cstcloud.cn", "myapp", 401, "AccessDenied", key + " (HTTP 401 AccessDenied)"},
		{"https://s3.cstcloud.cn", "", 404, "NoSuchBucket", "there is no bucket"},
		{"https://s3.example.com", "", 401, "AccessDenied", key + " (HTTP 401 AccessDenied)"},
		{"https://notcstcloud.cn", "", 401, "AccessDenied", key},
		{"https://cstcloud.cn.example.com", "", 401, "AccessDenied", key},
	} {
		status, code = c.status, c.code
		s, err := newS3(Config{URL: "s3://bkt", Endpoint: c.endpoint, PathStyle: true, User: "AKID", Password: "s", UserAgent: c.ua})
		if err != nil {
			t.Fatal(err)
		}
		_, _, got := s.get(ctx, version{})
		if got == nil || !strings.Contains(got.Error(), c.want) {
			t.Errorf("%+v: %v", c, got)
		}
		if app := errors.Is(got, errKeyApp); app != (c.want == errKeyApp.Error()) {
			t.Errorf("%+v: about the app %v: %v", c, app, got)
		}
		if c.want == errKeyApp.Error() {
			if _, _, err := s.head(ctx); !errors.Is(err, errKeyApp) {
				t.Errorf("%+v: HEAD: %v", c, err)
			}
		}
	}

	code = ""
	for _, c := range []struct {
		address, ua string
		status      int
		app         bool
	}{
		{"https://data.cstcloud.cn/dav", "", 401, true},
		{"https://data.cstcloud.cn/dav", "", 403, true},
		{"https://data.cstcloud.cn/dav", "Zotero/8.0", 401, false},
		{"https://data.cstcloud.cn/dav", "Zotero/8.0", 403, false},
		{"https://dav.example.com/dav", "", 401, false},
		{"https://dav.example.com/dav", "", 403, false},
	} {
		status = c.status
		d, err := newDAV(Config{URL: c.address, User: "me", Password: "pw", UserAgent: c.ua})
		if err != nil {
			t.Fatal(err)
		}
		said := map[string]error{}
		if c.status != 403 { // a read's 403 is a folder not made yet, the write's said
			_, _, said["get"] = d.get(ctx, version{})
		}
		_, said["put"] = d.put(ctx, []byte("x"), "")
		for op, err := range said {
			if err == nil || errors.Is(err, errPasswordApp) != c.app {
				t.Errorf("%+v: %s: %v", c, op, err)
			}
			if !c.app && c.status == 401 && !errors.Is(err, errLogin) {
				t.Errorf("%+v: %s: %v, want errLogin", c, op, err)
			}
		}
	}
}
