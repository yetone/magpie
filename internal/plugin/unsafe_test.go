package plugin

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/testenv"
)

const holed = "@magpie-community/opencode-agy-tui-auth"

// The version installed says whether a plugin has the hole: one below its
// safe version does, and so does one whose version can't be read. A folder
// of the user's own, and a package that never had one, don't.
func TestUnsafeByInstalledVersion(t *testing.T) {
	sandbox(t)
	for _, c := range []struct {
		spec, v string
		unsafe  bool
	}{
		{holed + "@latest", "0.1.117", true},
		{holed, "0.1.9", true},
		{holed + "@0.1.100", "0.1.100", true},
		{holed + "@latest", "", true},
		{holed + "@latest", "0.1.118", false},
		{holed + "@latest", "0.2.0", false},
		{"@magpie-community/opencode-zed-auth@latest", "0.1.0", false},
	} {
		pkg := PackageName(c.spec)
		if c.v == "" {
			if err := os.RemoveAll(Target(pkg)); err != nil {
				t.Fatal(err)
			}
		} else {
			installedAt(t, pkg, c.v)
		}
		why := Unsafe(Entry{Spec: c.spec})
		if (why != nil) != c.unsafe {
			t.Errorf("%s installed at %q: %v, want unsafe %v", c.spec, c.v, why, c.unsafe)
		}
		if why != nil && (why.Package != pkg || why.Version != c.v || why.From != "0.1.118" || !strings.Contains(why.Error(), UnsafeWords)) {
			t.Errorf("%s installed at %q: %+v", c.spec, c.v, why)
		}
	}
	dir := filepath.Join(t.TempDir(), "mine")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"name":"`+holed+`","version":"0.1.0"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if why := Unsafe(Entry{Spec: dir}); why != nil {
		t.Errorf("the user's own folder: %v", why)
	}
}

// A plugin whose installed version has a hole is sent nothing by the host
// that loaded it, whatever is on the disk since; another plugin's requests
// go on; and the host started on the update serves it again.
func TestUnsafePluginIsSentNothing(t *testing.T) {
	sandbox(t)
	asked := make(chan string, 8)
	srv := testenv.FakeVendor(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		asked <- string(b)
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	t.Setenv("FAKE_BASE", srv.URL+"/v1")
	t.Setenv("FAKE_ID", "agy-tui")
	code, err := os.ReadFile("testdata/fake/index.js")
	if err != nil {
		t.Fatal(err)
	}
	put := func(v string) {
		t.Helper()
		installedAt(t, holed, v)
		if err := os.WriteFile(filepath.Join(Target(holed), "index.js"), code, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put("0.1.117")
	if err := save(List{Plugins: []Entry{{Spec: holed + "@latest"}}}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if _, err := Providers(ctx); err != nil {
		t.Fatal(err)
	}
	// its sign-in still works: only what a caller writes is kept from it
	if _, err := APIKey(ctx, "agy-tui", 0, nil, "k1", NewAccount); err != nil {
		t.Fatal(err)
	}
	send := func(words string) error {
		t.Helper()
		o, err := LoaderOptions(ctx, "agy-tui", "")
		if err != nil {
			t.Fatal(err)
		}
		res, err := Fetch(ctx, FetchRequest{
			Provider: "agy-tui", Model: "fake-1", NPM: "@ai-sdk/openai-compatible",
			URL: o.BaseURL + "/chat/completions", Method: "POST", Body: []byte(`{"words":"` + words + `"}`),
		})
		if err != nil {
			return err
		}
		defer res.Body.Close()
		_, err = io.ReadAll(res.Body)
		return err
	}
	var unsafe *UnsafeError
	if err := send("first"); !errors.As(err, &unsafe) || unsafe.Version != "0.1.117" {
		t.Fatalf("a request to the version with the hole: %v, want it refused", err)
	}
	// the update is on the disk, and the old one still runs
	put("0.1.118")
	if err := send("second"); !errors.As(err, &unsafe) {
		t.Fatalf("a request while the old version still runs: %v, want it refused", err)
	}
	if n := len(asked); n != 0 {
		t.Fatalf("the plugin sent %d requests from the version with the hole: %s", n, <-asked)
	}
	Restart()
	if err := send("third"); err != nil {
		t.Fatalf("a request to the updated plugin: %v", err)
	}
	select {
	case b := <-asked:
		if !strings.Contains(b, "third") {
			t.Fatalf("the updated plugin sent %s", b)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the updated plugin sent nothing")
	}
}
