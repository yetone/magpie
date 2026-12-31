package plugin

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/testenv"
)

// stuckSoon has a host that answers nothing taken as stuck in a second, or
// in renewing while a sign-in is renewed. Called before sandbox, so it is
// put back after the hosts have ended.
func stuckSoon(t *testing.T, renewing time.Duration) {
	t.Helper()
	t.Cleanup(StuckSoonForTest(time.Second))
	stuckRenewing = renewing
}

// stuckHost is the host with the stuck plugin in it, signed in, and the
// fake one, whose requests go to a vendor that answers each after hold.
func stuckHost(t *testing.T, ctx context.Context, hold <-chan struct{}) *host {
	t.Helper()
	testenv.FakeVendor(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-hold:
		case <-r.Context().Done():
		}
		io.WriteString(w, "done")
	}))
	addStuck(t, ctx)
	if _, err := APIKey(ctx, "stuckco", 0, nil, "k-stuckco", NewAccount); err != nil {
		t.Fatal(err)
	}
	if _, err := APIKey(ctx, "fakeco", 0, nil, "k-fakeco", NewAccount); err != nil {
		t.Fatal(err)
	}
	h := currentHost()
	if h == nil {
		t.Fatal("no host runs")
	}
	return h
}

// ask sends a request through the fake plugin and reads its reply.
func ask(ctx context.Context) error {
	res, err := Fetch(ctx, FetchRequest{
		Provider: "fakeco", URL: os.Getenv("FAKE_BASE") + "/chat/completions", Method: "POST",
		Headers: map[string]string{"content-type": "application/json"}, Body: []byte(`{"model":"fake-1"}`),
	})
	if err != nil {
		return err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err == nil && string(b) != "done" {
		err = fmt.Errorf("%d %s", res.StatusCode, b)
	}
	return err
}

// A plugin that never gives the host's thread back, as one whose pattern
// backtracks over what a model wrote, no longer stops every plugin until
// magpie is started again: the host is ended, what waited on it fails
// saying why, and the next requests are answered by a new one.
func TestStuckHostIsStartedAgain(t *testing.T) {
	stuckSoon(t, 0)
	sandbox(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	spin := filepath.Join(t.TempDir(), "spin")
	t.Setenv("STUCK_SPIN", spin)
	hold := make(chan struct{})
	h := stuckHost(t, ctx, hold)
	if err := os.WriteFile(spin, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	// another plugin's request, on its way when the thread is taken
	other := make(chan error, 1)
	go func() { other <- ask(ctx) }()
	waitFor(t, "the other plugin's request is the host's", func() bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		return len(h.calls) > 0
	})
	short, done := context.WithTimeout(ctx, 30*time.Second)
	defer done()
	if _, err := AccountUsage(short, "stuckco", ""); !errors.Is(err, ErrHostStuck) {
		t.Fatalf("the usage of the plugin that holds the host = %v, want %v", err, ErrHostStuck)
	}
	select {
	case err := <-other:
		if !errors.Is(err, ErrHostStuck) {
			t.Errorf("the other plugin's request = %v, want %v", err, ErrHostStuck)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the other plugin's request still waits on a host that has ended")
	}
	close(hold)
	if err := ask(ctx); err != nil {
		t.Errorf("a request after the stuck host was ended: %v", err)
	}
	if _, err := AccountUsage(ctx, "stuckco", ""); err != nil {
		t.Errorf("the plugin that held the host, asked again: %v", err)
	}
	if now := currentHost(); now == nil || now == h {
		t.Errorf("the host that was stuck still takes the calls")
	}
}

// A host renewing a sign-in is given longer: the token the vendor may have
// answered with is lost with it.
func TestStuckHostRenewingIsGivenLonger(t *testing.T) {
	stuckSoon(t, 4*time.Second)
	sandbox(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	spin := filepath.Join(t.TempDir(), "spin")
	t.Setenv("STUCK_SPIN", spin)
	h := stuckHost(t, ctx, nil)
	if err := os.WriteFile(spin, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	h.renewing.Store(1)
	start := time.Now()
	if _, err := AccountUsage(ctx, "stuckco", ""); !errors.Is(err, ErrHostStuck) {
		t.Fatalf("usage = %v, want %v", err, ErrHostStuck)
	}
	if took := time.Since(start); took < 4*time.Second {
		t.Errorf("a host renewing a sign-in was ended after %v, want 4s at least", took)
	}
}

// A host whose thread is only waiting, as while a program a plugin runs
// asks the user something, or that works hard but gives its thread back,
// is left to it.
func TestHostNotStuckIsKept(t *testing.T) {
	for _, c := range []struct{ name, env string }{
		{"its thread waits", "STUCK_ASLEEP"},
		{"it works and answers", "STUCK_BUSY"},
	} {
		t.Run(c.name, func(t *testing.T) {
			stuckSoon(t, 0)
			sandbox(t)
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()
			t.Setenv(c.env, "4000")
			h := stuckHost(t, ctx, nil)
			if _, err := AccountUsage(ctx, "stuckco", ""); err != nil {
				t.Errorf("its answer = %v", err)
			}
			if !h.alive() || currentHost() != h {
				t.Error("the host was ended")
			}
		})
	}
}

// A long line taken in counts as a word from the host, which reads it on
// the thread that would answer the ping behind it; a short one, which a
// pipe holds with nobody reading, doesn't.
func TestLongLineReadIsAWordFromTheHost(t *testing.T) {
	var got bytes.Buffer
	h := &host{in: nopIn{&got}}
	fed := &fedWriter{h: h}
	if err := (writeReq{b: pingLine}).writeTo(fed); err != nil {
		t.Fatal(err)
	}
	if n := h.heard.Load(); n != 0 {
		t.Errorf("a ping written counts as %d words from the host", n)
	}
	fed.n = 0
	if err := (writeReq{b: []byte(`{"body":"`), body: make([]byte, 1<<20), rest: [2][]byte{[]byte("\"}\n")}}).writeTo(fed); err != nil {
		t.Fatal(err)
	}
	if h.heard.Load() == 0 {
		t.Error("a megabyte the host took in counts as no word from it")
	}
	if got.Len() < 1<<20 {
		t.Errorf("%d bytes went to the host", got.Len())
	}
}

type nopIn struct{ io.Writer }

func (nopIn) Close() error { return nil }
