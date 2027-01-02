package gateway

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/gwmw"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

// goneMasker holds a request until its agent gives up, then fails as
// masking.images does for one that ended before its images were read.
type goneMasker struct{ heldMasker }

func (m goneMasker) JSONHitsContext(ctx context.Context, b []byte) ([]byte, []gwmw.Hit) {
	m.hold(ctx)
	if err := ctx.Err(); err != nil {
		panic("the request ended before its images were read: " + err.Error())
	}
	return b, nil
}

// failingMasker can't mask anything.
type failingMasker struct{ heldMasker }

func (failingMasker) JSONHitsContext(context.Context, []byte) ([]byte, []gwmw.Hit) {
	panic("no reader for its images")
}

// maskingRoute is the one route and the one usage row of a request for
// model that masking ended, once both are there. What was asked, which
// isn't masked, is in no log.
func maskingRoute(t *testing.T, s *Server, model string) (Route, usage.Record) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		rs, recs := routesOf(s, model), usage.Load(time.Time{})
		if len(rs) == 1 && rs[0].Done && len(recs) == 1 {
			calls := s.Recent()
			if len(calls) != 1 || calls[0].Status != rs[0].Status {
				t.Errorf("recent calls: %+v", calls)
			}
			for _, c := range calls {
				if strings.Contains(c.RequestBody, "my own words") {
					t.Errorf("the log kept words that weren't masked: %s", c.RequestBody)
				}
			}
			return rs[0], recs[0]
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d routes %+v, %d usage rows, want one of each, done", len(rs), rs, len(recs))
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func maskingFails(t *testing.T, m gwmw.Masker) (*Server, *httptest.Server) {
	t.Helper()
	unroutedLimits(t, 10*time.Millisecond, time.Minute)
	fresh(t)
	if err := settings.Save(settings.Settings{Redact: true}); err != nil {
		t.Fatal(err)
	}
	slowOn(t, "a", http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("a request that wasn't masked was sent")
	}))
	withoutMasker(t)
	t.Cleanup(gwmw.Mask(m))
	s := New()
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)
	return s, srv
}

// chen on Discord: a request of 41 pictures was masked for minutes after a
// restart, its agent gave up after two, and neither Routing nor Usage had
// anything of it: the row that showed it waiting was taken off as it
// ended. It stays, as its agent's cancel, with the time masking had taken.
func TestRequestCanceledWhileMaskedIsShown(t *testing.T) {
	m := goneMasker{heldMasker{let: make(chan struct{}), entered: make(chan struct{}), once: new(sync.Once)}}
	s, srv := maskingFails(t, m)
	ctx, leave := context.WithCancel(t.Context())
	defer leave()
	req, err := http.NewRequestWithContext(ctx, "POST", srv.URL+"/v1/chat/completions", strings.NewReader(
		`{"model":"a/m","stream":true,"messages":[{"role":"user","content":"my own words"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	ended := make(chan error, 1)
	go func() {
		res, err := http.DefaultClient.Do(req)
		if err == nil {
			res.Body.Close()
		}
		ended <- err
	}()
	select {
	case <-m.entered:
	case <-time.After(10 * time.Second):
		t.Fatal("the request never reached the masker")
	}
	// Left at once, masking ended within one step of Windows' clock, and
	// its time read as 0 (#12189).
	time.Sleep(50 * time.Millisecond)
	leave()
	if err := <-ended; !errors.Is(err, context.Canceled) {
		t.Fatalf("the agent's request ended with %v", err)
	}
	rt, rec := maskingRoute(t, s, "a/m")
	if rt.Status != usage.StatusCanceled || rt.Error != usage.AgentCanceled || rt.Masking < 1 {
		t.Errorf("route: status %d %q, masking %d ms", rt.Status, rt.Error, rt.Masking)
	}
	if !rec.Canceled() || rec.Masking < 1 || rec.RouteID != rt.ID {
		t.Errorf("usage row: status %d %q, masking %d ms, route %d of %d", rec.Status, rec.Error, rec.Masking, rec.RouteID, rt.ID)
	}
}

// One masking couldn't read is there as the failure it was, with why, on
// the path Codex's own sign-in takes too.
func TestRequestMaskingFailedIsShown(t *testing.T) {
	for _, c := range []struct{ name, path, model, body string }{
		{"serve", "/v1/chat/completions", "a/m", `{"model":"a/m","messages":[{"role":"user","content":"my own words"}]}`},
		{"codex", CodexPath + "/responses", "gpt-5.5", `{"model":"gpt-5.5","stream":true,"input":[{"role":"user","content":"my own words"}]}`},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, srv := maskingFails(t, failingMasker{})
			res, err := http.Post(srv.URL+c.path, "application/json", strings.NewReader(c.body))
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			if res.StatusCode != http.StatusServiceUnavailable {
				b, _ := io.ReadAll(res.Body)
				t.Fatalf("answered %d %q", res.StatusCode, b)
			}
			rt, rec := maskingRoute(t, s, c.model)
			if rt.Status != http.StatusServiceUnavailable || !strings.Contains(rt.Error, "no reader for its images") {
				t.Errorf("route: status %d %q", rt.Status, rt.Error)
			}
			if rec.Status != http.StatusServiceUnavailable || rec.Canceled() || !strings.Contains(rec.Error, "no reader for its images") {
				t.Errorf("usage row: status %d %q", rec.Status, rec.Error)
			}
		})
	}
}
