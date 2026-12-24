package cli

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/davsync"
	"github.com/yetone/magpie/internal/provider"
)

// forApp is the server at to as one that takes a key only from the app it
// was made for: 401 unless the User-Agent has app in it.
func forApp(t *testing.T, to, app string) string {
	t.Helper()
	u, err := url.Parse(to)
	if err != nil {
		t.Fatal(err)
	}
	proxy := httputil.NewSingleHostReverseProxy(&url.URL{Scheme: u.Scheme, Host: u.Host})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(strings.ToLower(r.UserAgent()), app) {
			w.WriteHeader(http.StatusUnauthorized)
			w.Write([]byte("<Error><Code>AccessDenied</Code></Error>"))
			return
		}
		proxy.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv.URL + u.Path
}

// A server whose keys each work from one app only (zxg1350480 on X,
// #11241): magpie s3 and magpie webdav take that app's name, say it, keep it
// through a move and take it away again; the other kinds have no such field.
func TestSyncCmdUserAgent(t *testing.T) {
	webdavHome(t)
	provider.Save(provider.Provider{ID: "deepseek", Name: "DeepSeek", Chat: "https://api.deepseek.com/v1", Key: "k1"})
	bucket := newS3Server(t, "AKID")
	at := forApp(t, bucket.url, "rclone")

	piped(t, "s3cr3t", "correct horse")
	on := []string{"on", "s3://bkt", "endpoint=" + at, "access-key-id=AKID", "path-style=yes"}
	if out, err := printed(t, func() error { return s3Cmd(on) }); err == nil && davsync.Status().Error == "" {
		t.Fatalf("synced without the app's name:\n%s", out)
	}
	piped(t, "s3cr3t", "correct horse")
	if err := s3Cmd(append(on, "user-agent=rclone/v1.71.0")); err != nil {
		t.Fatal(err)
	}
	if v := davsync.Status(); v.Error != "" || v.UserAgent != "rclone/v1.71.0" || len(bucket.object("/bkt/magpie/magpie.magpie-backup")) == 0 {
		t.Fatalf("on: %+v", v)
	}
	out, err := printed(t, func() error { return s3Cmd(nil) })
	if err != nil || !strings.Contains(out, "User-Agent rclone/v1.71.0") {
		t.Fatalf("magpie s3 doesn't say it: %v\n%s", err, out)
	}
	// another field changed: it stays
	if err := s3Cmd([]string{"set", "region=us-east-1"}); err != nil {
		t.Fatal(err)
	}
	if c, _ := davsync.Load(); c.UserAgent != "rclone/v1.71.0" {
		t.Fatalf("after another field was set: %q", c.UserAgent)
	}
	// one that can't be a header is refused, and what was there stays
	if err := s3Cmd([]string{"set", "user-agent=rclone\r\nX-Other: 1"}); err == nil || !strings.Contains(err.Error(), "line break") {
		t.Fatalf("a line break: %v", err)
	}
	if c, _ := davsync.Load(); c.UserAgent != "rclone/v1.71.0" {
		t.Fatalf("after the refused one: %q", c.UserAgent)
	}

	// WebDAV's is its own, and S3's comes back with its server
	dav := newDAVServer(t, "pw")
	davAt := forApp(t, dav.url, "zotero")
	piped(t, "pw")
	if err := webdavCmd([]string{"on", davAt, "user=me", "user-agent=Zotero/8.0"}); err != nil {
		t.Fatal(err)
	}
	if v := davsync.Status(); v.Error != "" || v.Kind != "webdav" || v.UserAgent != "Zotero/8.0" || len(dav.file()) == 0 {
		t.Fatalf("to WebDAV: %+v", v)
	}
	if out, err := printed(t, func() error { return webdavCmd(nil) }); err != nil || !strings.Contains(out, "User-Agent Zotero/8.0") {
		t.Fatalf("magpie webdav doesn't say it: %v\n%s", err, out)
	}
	piped(t)
	if err := s3Cmd([]string{"on"}); err != nil {
		t.Fatal(err)
	}
	if c, _ := davsync.Load(); !c.S3() || c.UserAgent != "rclone/v1.71.0" {
		t.Fatalf("back to S3: %+v", c)
	}

	// taken away: Go's own again, which this server refuses
	s3Cmd([]string{"set", "user-agent="})
	if c, _ := davsync.Load(); c.UserAgent != "" {
		t.Fatalf("user-agent= left %q", c.UserAgent)
	}
	if out, _ := printed(t, func() error { return s3Cmd(nil) }); strings.Contains(out, "User-Agent") {
		t.Fatalf("still said:\n%s", out)
	}

	if err := githubCmd([]string{"on", "github://me/private", "user-agent=x"}); err == nil || !strings.Contains(err.Error(), `unknown field "user-agent"`) {
		t.Fatalf("GitHub sync took it: %v", err)
	}
}

// What a refusal by a server of cstcloud.cn means is said with the command
// that sets the app's name after it: by the sync that was refused, and by
// magpie s3 and magpie webdav after it. Another server's refusal names no
// command, and neither does the error itself, which the app shows too.
func TestSyncCmdSaysHowToSetUserAgent(t *testing.T) {
	webdavHome(t)
	provider.Save(provider.Provider{ID: "deepseek", Name: "DeepSeek", Chat: "https://api.deepseek.com/v1", Key: "k1"})
	// every server is this one, reached as a proxy: nothing is asked of the
	// network
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		w.Write([]byte("<Error><Code>AccessDenied</Code></Error>"))
	}))
	t.Cleanup(srv.Close)
	at, _ := url.Parse(srv.URL)
	tr := http.DefaultTransport.(*http.Transport)
	was := tr.Proxy
	tr.Proxy = http.ProxyURL(at)
	t.Cleanup(func() { tr.Proxy = was })

	for _, c := range []struct {
		cmd  func([]string) error
		args []string
		how  string
	}{
		{s3Cmd, []string{"on", "s3://bkt", "endpoint=http://s3.cstcloud.cn", "access-key-id=AKID", "path-style=yes"}, "(here: magpie s3 set user-agent=…)"},
		{s3Cmd, []string{"on", "s3://bkt", "endpoint=http://s3.example.com", "access-key-id=AKID", "path-style=yes"}, ""},
		{webdavCmd, []string{"on", "http://data.cstcloud.cn/dav", "user=me"}, "(here: magpie webdav set user-agent=…)"},
		{webdavCmd, []string{"on", "http://dav.example.com/dav", "user=me"}, ""},
	} {
		piped(t, "s3cr3t", "correct horse")
		_, err := printed(t, func() error { return c.cmd(c.args) })
		_, now := printed(t, func() error { return c.cmd([]string{"now"}) })
		shown, _ := printed(t, func() error { return c.cmd(nil) })
		for what, said := range map[string]string{"on": fmt.Sprint(err), "now": fmt.Sprint(now), "show": shown} {
			if !strings.Contains(said, "couldn't sync: ") {
				t.Fatalf("%v: %s: no refusal: %s", c.args, what, said)
			}
			if n := strings.Count(said, "user-agent="); c.how == "" && n != 0 || c.how != "" && (n != 1 || !strings.Contains(said, c.how)) {
				t.Errorf("%v: %s: %q, want %q once", c.args, what, said, c.how)
			}
		}
		if e := davsync.Status().Error; e == "" || strings.Contains(e, "user-agent=") {
			t.Errorf("%v: the error itself: %q", c.args, e)
		}
		if err := davsync.Off(); err != nil {
			t.Fatal(err)
		}
	}
}
