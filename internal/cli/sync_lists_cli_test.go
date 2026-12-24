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
	sync := func() (out, errs string, err error) {
		t.Helper()
		r, w, perr := os.Pipe()
		if perr != nil {
			t.Fatal(perr)
		}
		old := os.Stderr
		os.Stderr = w
		said := make(chan []byte)
		go func() { b, _ := io.ReadAll(r); said <- b }()
		out, err = stdoutOf(t, func() error { return run([]string{"sync"}) })
		os.Stderr = old
		w.Close()
		return out, string(<-said), err
	}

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
