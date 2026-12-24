package plugin

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/ghtoken"
)

// Why a source couldn't say is told in a word the page has in every
// language, whatever the system or the proxy called it; the way it was
// asked is told only when it wasn't reached.
func TestAdvisoryReasonWords(t *testing.T) {
	depsSandbox(t, nil, `{"plugins":[]}`)
	asked := func(err error) error { return &url.Error{Op: "Post", URL: advisoryBulk, Err: err} }
	dial := func(err error) *net.OpError { return &net.OpError{Op: "dial", Net: "tcp", Err: err} }
	refused := os.NewSyscallError("connect", syscall.ECONNREFUSED)
	for _, c := range []struct {
		name, why string
		err       error
		reached   bool
	}{
		{"its time is up", "no answer", asked(context.DeadlineExceeded), false},
		{"the connection's own time is up", "no answer", asked(dial(os.ErrDeadlineExceeded)), false},
		{"refused", "connection refused", asked(dial(refused)), false},
		{"refused on Windows", "connection refused", asked(dial(os.NewSyscallError("connectex", syscall.Errno(10061)))), false},
		{"no such name", "can't reach", asked(dial(&net.DNSError{Err: "no such host", Name: "registry.npmjs.org", IsNotFound: true})), false},
		{"reset", "can't reach", asked(&net.OpError{Op: "read", Net: "tcp", Err: os.NewSyscallError("read", syscall.ECONNRESET)}), false},
		{"an HTTP proxy that is off", "proxy not reachable", asked(&net.OpError{Op: "proxyconnect", Net: "tcp", Err: dial(refused)}), false},
		{"a SOCKS proxy that is off", "proxy not reachable", asked(&net.OpError{Op: "socks connect", Net: "tcp", Err: dial(refused)}), false},
		{"a SOCKS proxy that can't reach it", "can't reach", asked(&net.OpError{Op: "socks connect", Net: "tcp", Err: errors.New("unknown error host unreachable")}), false},
		{"a status", "HTTP 503", &statusError{URL: advisoryBulk, Code: 503, Status: "503 Service Unavailable"}, true},
		{"not JSON", "bad reply", fmt.Errorf("unreadable answer from %s: %w", advisoryBulk, errors.New("invalid character '<'")), true},
	} {
		e := &AdvisoryUnknownError{Err: unsaidBy(context.Background(), advisoryBulk, time.Now(), c.err)}
		rs := e.Reasons()
		if len(rs) != 1 || rs[0].Source != "npm" || rs[0].Why != c.why || (rs[0].Proxy == "") != c.reached {
			t.Errorf("%s: %+v, want npm, %q, with the way it was asked %v", c.name, rs, c.why, !c.reached)
		}
		if !errors.Is(e, c.err) || !strings.HasPrefix(rs[0].Error(), hostOf(advisoryBulk)+": ") {
			t.Errorf("%s: %v lost its error or its host", c.name, e)
		}
	}
	e := &AdvisoryUnknownError{Err: unsaidBy(context.Background(), advisoryGitHub, time.Now(), ghtoken.Limited{})}
	if rs := e.Reasons(); len(rs) != 1 || rs[0].Source != "" || rs[0].Why != "GitHub is turning requests away for now" || rs[0].Proxy != "" {
		t.Errorf("GitHub's limit: %+v", rs)
	}
	if rs := (&AdvisoryUnknownError{Err: errors.New(`"latest" isn't an exact version`)}).Reasons(); len(rs) != 0 {
		t.Errorf("no source was asked: %+v", rs)
	}
}

// A version neither could be asked about says both, in the order they were
// asked, a registry of the user's by its host.
func TestUncheckedSaysEachSource(t *testing.T) {
	depsSandbox(t, nil, `{"plugins":[]}`)
	serveAdvisories(t)
	hangingNPM(t)
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	advisoryGitHub = gone.URL + "/advisories"
	advisoryTimes(t, 10*time.Millisecond, 200*time.Millisecond)
	said := func(err error) string {
		var ue *AdvisoryUnknownError
		if !errors.As(err, &ue) {
			t.Fatalf("%v, want an AdvisoryUnknownError", err)
		}
		var out []string
		for _, r := range ue.Reasons() {
			out = append(out, r.Source+" "+r.Why+" "+r.Proxy)
		}
		return strings.Join(out, ", ")
	}
	if got, want := said(CheckVersion(ctxMinute(t), malPkg, cleanVer)), "npm no answer direct, GitHub connection refused direct"; got != want {
		t.Errorf("%s\nwant %s", got, want)
	}
	own := httptest.NewServer(http.NotFoundHandler())
	defer own.Close()
	t.Setenv("NPM_CONFIG_REGISTRY", own.URL)
	if got, want := said(CheckVersion(ctxMinute(t), malPkg, cleanVer)), hostOf(own.URL)+" HTTP 404 , npm no answer direct, GitHub connection refused direct"; got != want {
		t.Errorf("%s\nwant %s", got, want)
	}
}
