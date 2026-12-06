package plugin

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/testenv"
)

// An account's info, which a request is built from, is built again for a
// change to that account's sign-in or to the options, and for nothing
// else; and the requests that find it gone share one build. Any account's
// sign-in saved again (a token renewed, a plugin keeping a field beside
// it) dropped every account's info, and each request that came on an
// account whose info was gone built its own: every request to zen-free
// beside a plugin that saves its sign-in as it is used asked zen-free's
// models hook, which downloads its 2.6 MB catalog each time it is asked
// (#8734, plugins#1443: 41 to 73 MB a minute). Red on the old code: the
// other account's renewal and the concurrent requests each ask the hook.
func TestInfoBuiltPerAccountOnce(t *testing.T) {
	sandbox(t)
	srv := testenv.FakeVendor(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "ok")
	}))
	defer srv.Close()
	// the vendor's list, which takes a while, as zen-free's catalog does
	list := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(300 * time.Millisecond)
		io.WriteString(w, "extra")
	}))
	defer list.Close()
	t.Setenv("FAKE_MODELS", list.URL)
	log := filepath.Join(t.TempDir(), "models.log")
	t.Setenv("FAKE_MODELS_LOG", log)
	asked := func(who string) int {
		b, _ := os.ReadFile(log)
		return strings.Count(string(b), "asked "+who+"\n")
	}
	abs, _ := filepath.Abs("testdata/fake/index.js")
	if err := os.MkdirAll(settings.Dir(), 0o700); err != nil {
		t.Fatal(err)
	}
	refreshWriteList(t, abs)
	// two accounts, written before the host starts so no sign-in is told
	// as it runs: one keyed, one whose token is past its time, renewed
	// and saved again by its first request
	if err := os.WriteFile(AuthPath(), []byte(`{"fakeco":{"type":"api","key":"k1"},"fakeco#2":{"type":"oauth","refresh":"r2","access":"old","expires":1}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if _, err := Providers(ctx); err != nil {
		t.Fatal(err)
	}
	fetch := func(account string) {
		t.Helper()
		res, err := Fetch(ctx, FetchRequest{Provider: "fakeco", Account: account, Model: "fake-1", NPM: "@ai-sdk/openai-compatible",
			URL: srv.URL + "/v1/chat/completions", Method: "POST", Body: []byte(`{}`)})
		if err != nil {
			t.Error(err)
			return
		}
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if string(b) != "ok" {
			t.Errorf("answered %q", b)
		}
	}
	fetch("fakeco")
	n := asked("k1")

	// the other account's request renews its token and saves it: the
	// first account's info stays
	fetch("fakeco#2")
	b, _ := os.ReadFile(AuthPath())
	if !strings.Contains(string(b), "fresh-r2") {
		t.Fatalf("the second account's token wasn't renewed and saved: %s", b)
	}
	for range 5 {
		fetch("fakeco")
	}
	if got := asked("k1") - n; got != 0 {
		t.Fatalf("after another account's sign-in was saved, 5 requests asked the first account's models hook %d times, want 0", got)
	}

	// new options drop every info: the requests that come at once share
	// one build
	if err := SetProviderOptions(ctx); err != nil {
		t.Fatal(err)
	}
	n = asked("k1")
	var wg sync.WaitGroup
	for range 5 {
		wg.Add(1)
		go func() { defer wg.Done(); fetch("fakeco") }()
	}
	wg.Wait()
	if got := asked("k1") - n; got != 1 {
		t.Fatalf("after new options 5 requests at once asked the models hook %d times, want 1", got)
	}
}
