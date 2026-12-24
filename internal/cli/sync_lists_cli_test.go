package cli

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
)

// `magpie sync` with no models.dev still reads every provider's list, and
// says models.dev's part wasn't, as its error; a provider that can't be
// read is named with why (#7026).
func TestSyncReadsTheListsWithoutModelsDev(t *testing.T) {
	home := t.TempDir()
	testenv.SetHome(t, home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	var down atomic.Bool
	for _, id := range []string{"one", "two"} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if id == "two" && down.Load() {
				http.Error(w, "closed for the night", http.StatusServiceUnavailable)
				return
			}
			fmt.Fprintf(w, `{"data":[{"id":"%s-1"},{"id":"%s-2"}]}`, id, id)
		}))
		t.Cleanup(srv.Close)
		if err := provider.Save(provider.Provider{ID: id, Name: strings.ToUpper(id), Chat: srv.URL + "/v1", Key: "sk-" + id}); err != nil {
			t.Fatal(err)
		}
	}
	sync := func() (out, errs string, err error) { return bothOf(t, "sync") }

	t.Cleanup(catalog.KeepFreshForTest("http://" + testenv.DeadAddr(t) + "/api.json"))
	out, errs, err := sync()
	if err == nil || !strings.Contains(err.Error(), "models.dev catalog wasn't read") || !strings.Contains(err.Error(), "/api.json") {
		t.Errorf("the error is %v, want models.dev's", err)
	}
	if !strings.Contains(out, "model lists: one (2), two (2)") || strings.Contains(out, "catalog saved") || errs != "" {
		t.Errorf("said %q and %q, want both lists and no saved catalog", out, errs)
	}

	mdev := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"openai":{"id":"openai","name":"OpenAI","models":{"gpt-6":{"id":"gpt-6","name":"GPT-6"}}}}`)
	}))
	t.Cleanup(mdev.Close)
	t.Cleanup(catalog.KeepFreshForTest(mdev.URL + "/api.json"))
	down.Store(true)
	out, errs, err = sync()
	if err != nil {
		t.Errorf("models.dev read, the error is %v", err)
	}
	if !strings.Contains(out, "catalog saved to") || !strings.Contains(out, "model lists: one (2)\n") {
		t.Errorf("said %q, want the saved catalog and one's list", out)
	}
	if !strings.Contains(errs, "two: its list wasn't read: ") || !strings.Contains(errs, "503") {
		t.Errorf("told %q of two, want why it wasn't read", errs)
	}
}

// bothOf runs magpie with args, and gives what it said on stdout and
// stderr.
func bothOf(t *testing.T, args ...string) (out, errs string, err error) {
	t.Helper()
	r, w, perr := os.Pipe()
	if perr != nil {
		t.Fatal(perr)
	}
	old := os.Stderr
	os.Stderr = w
	said := make(chan []byte)
	go func() { b, _ := io.ReadAll(r); said <- b }()
	out, err = stdoutOf(t, func() error { return run(args) })
	os.Stderr = old
	w.Close()
	return out, string(<-said), err
}

// A provider of several keys, some of them refused (#9997): `magpie sync`
// and `magpie provider models` count the models the others list and say
// how many keys weren't read, and why.
func TestSyncCountsTheKeysNotRead(t *testing.T) {
	home := t.TempDir()
	testenv.SetHome(t, home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api.json":
			io.WriteString(w, `{"openai":{"id":"openai","name":"OpenAI","models":{"gpt-6":{"id":"gpt-6","name":"GPT-6"}}}}`)
		case r.Header.Get("Authorization") != "Bearer sk-b":
			http.Error(w, "too many requests", http.StatusTooManyRequests)
		default:
			io.WriteString(w, `{"data":[{"id":"m1"},{"id":"m2"}]}`)
		}
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(catalog.KeepFreshForTest(srv.URL + "/api.json"))
	if err := provider.Save(provider.Provider{ID: "nv", Name: "NVIDIA", Chat: srv.URL + "/v1", Key: "sk-a", Keys: []provider.KeyAccount{{Key: "sk-b"}, {Key: "sk-c"}}}); err != nil {
		t.Fatal(err)
	}
	const want = "2 of 3 keys not read, which keep the models they had: "
	out, errs, err := bothOf(t, "sync")
	if err != nil || !strings.Contains(out, "model lists: nv (2)\n") || !strings.Contains(errs, "nv: "+want) || !strings.Contains(errs, "429") {
		t.Errorf("sync said %q and %q, %v", out, errs, err)
	}
	out, _, err = bothOf(t, "provider", "models", "nv")
	if err != nil || !strings.Contains(out, "2 models from") || !strings.Contains(out, want) || !strings.Contains(out, "429") {
		t.Errorf("provider models said %q, %v", out, err)
	}
}
