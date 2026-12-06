package plugin

import (
	"context"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/testenv"
)

// A plugin's own client.auth.set that can't be saved (plugin-auth.json
// held by another program on Windows) is said in magpie's log: the
// rejection went to the plugin alone, and a plugin that let it go lost
// the vendor's renewed token without a word (#8763).
func TestFailedAuthSetIsLogged(t *testing.T) {
	sandbox(t)
	srv := testenv.FakeVendor(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "{}")
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	abs, _ := filepath.Abs("testdata/fake/index.js")
	if _, err := Add(ctx, abs); err != nil {
		t.Fatal(err)
	}
	// ended: the plugin's fetch renews it and saves what it got
	k, err := Import(ctx, "fakeco", map[string]any{"type": "oauth", "refresh": "r-held", "access": "stale", "expires": 0, "accountId": "held@fake"})
	if err != nil {
		t.Fatal(err)
	}
	logs := &syncBuf{}
	old := log.Writer()
	log.SetOutput(logs)
	t.Cleanup(func() { log.SetOutput(old) })
	// plugin-auth.json can't be replaced: the copy kept before each write
	// (plugin-auth.json.bak) is a folder, so every write fails
	bak := AuthPath() + ".bak"
	if err := os.RemoveAll(bak); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(bak, "held"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(bak) })
	if res, err := Fetch(ctx, FetchRequest{Provider: "fakeco", Account: k, Model: "fake-1", URL: srv.URL + "/v1/chat/completions", Method: "POST", Body: []byte(`{}`)}); err == nil {
		io.ReadAll(res.Body)
		res.Body.Close()
	}
	const said = "auth.set: saving the sign-in: "
	for end := time.Now().Add(10 * time.Second); logs.count(said) == 0 && time.Now().Before(end); {
		time.Sleep(10 * time.Millisecond)
	}
	if logs.count(said) == 0 {
		t.Fatalf("a failed auth.set wasn't logged:\n%s", logs.b.String())
	}
}
