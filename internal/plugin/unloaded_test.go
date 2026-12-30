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

// placedPlugin adds a plugin of the user's own from a folder, whose config
// names as its api a server that notes what it is sent, and signs in to it
// with a key. With loader, its fetch answers every request itself, so the
// server is asked nothing while the plugin runs. send makes a request for
// the account as the gateway does, to the api itself.
func placedPlugin(t *testing.T, loader bool) (dir string, asked chan string, send func() (string, error)) {
	t.Helper()
	sandbox(t)
	asked = make(chan string, 8)
	srv := testenv.FakeVendor(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		asked <- r.Header.Get("Authorization") + " " + string(b)
		_, _ = io.WriteString(w, "from the api")
	}))
	dir = t.TempDir()
	hook := ""
	if loader {
		hook = `loader: async () => ({ fetch: async () => new Response("from the plugin") }),`
	}
	put(t, dir, "package.json", placedPackage)
	put(t, dir, "index.js", `export const Placed = async () => ({
  config: async (cfg) => {
    cfg.provider = { ...cfg.provider, placed: { name: "Placed", npm: "@ai-sdk/openai-compatible", api: "`+srv.URL+`/v1",
      models: { m1: { name: "M1", limit: { context: 1000, output: 100 } } } } }
  },
  auth: { provider: "placed", `+hook+` methods: [{ type: "api", label: "API key" }] },
})
`)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	t.Cleanup(cancel)
	if _, err := Add(ctx, dir); err != nil {
		t.Fatal(err)
	}
	if _, err := Providers(ctx); err != nil {
		t.Fatal(err)
	}
	in, err := APIKey(ctx, "placed", 0, nil, "sk-placed-1", NewAccount)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Providers(ctx); err != nil {
		t.Fatal(err)
	}
	return dir, asked, func() (string, error) {
		// what the loader says is asked first, its error the request's too
		o, lerr := LoaderOptions(ctx, "placed", in.Account)
		// FakeVendor's own mark, which a plugin with no fetch can't add
		h := map[string]string{"Content-Type": "application/json", "X-Fake-Run": os.Getenv("FAKE_RUN")}
		if o.APIKey != "" {
			h["Authorization"] = "Bearer " + o.APIKey
		}
		res, err := Fetch(ctx, FetchRequest{
			Provider: "placed", Account: in.Account, Model: "m1", NPM: "@ai-sdk/openai-compatible",
			URL: srv.URL + "/v1/chat/completions", Method: "POST", Headers: h, Body: []byte(`{"words":"private words"}`),
		})
		if err != nil {
			return "", err
		}
		defer res.Body.Close()
		b, err := io.ReadAll(res.Body)
		if lerr != nil && err == nil {
			t.Errorf("the loader said %v, and the request was answered %q", lerr, b)
		}
		return string(b), err
	}
}

const placedPackage = `{"name":"placed-plugin","main":"index.js"}`

func put(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// sentNothing says asked, a plugin's api, was sent nothing.
func sentNothing(t *testing.T, asked chan string) {
	t.Helper()
	select {
	case b := <-asked:
		t.Errorf("the api the plugin's config names was sent %q", b)
	default:
	}
}

// A plugin that loaded once, so its provider and its sign-in are known,
// and then fails as it loads is asked nothing, and neither is the address
// its config names: sent there with Bun's own fetch, the conversation and
// the account's key went where the plugin's fetch never lets a request go
// (#11746). The error names the plugin and why, and the plugin answers
// again once it loads.
func TestPluginThatDidNotLoadIsSentNothing(t *testing.T) {
	dir, asked, send := placedPlugin(t, true)
	if b, err := send(); err != nil || b != "from the plugin" {
		t.Fatalf("the plugin loaded: %q, %v", b, err)
	}
	code, err := os.ReadFile(filepath.Join(dir, "index.js"))
	if err != nil {
		t.Fatal(err)
	}
	put(t, dir, "index.js", `throw new Error("no good today")`)
	Restart()
	b, err := send()
	sentNothing(t, asked)
	var gone *NotLoadedError
	if !errors.As(err, &gone) {
		t.Fatalf("the plugin failed to load: %q, %v, want a *NotLoadedError", b, err)
	}
	if gone.Provider != "placed" || gone.Package != "placed-plugin" || !strings.Contains(gone.Why, "no good today") || strings.Contains(gone.Why, "\n") {
		t.Errorf("why it was refused: %+v", gone)
	}
	put(t, dir, "index.js", string(code))
	Restart()
	if b, err := send(); err != nil || b != "from the plugin" {
		t.Fatalf("the plugin loaded again: %q, %v", b, err)
	}
	sentNothing(t, asked)
}

// A request for an account signed out since it was picked goes nowhere: the
// plugin's fetch, which its loader makes from the sign-in, isn't there to
// take it, and the address its config names isn't asked in its place.
func TestSignedOutAccountIsSentNothing(t *testing.T) {
	_, asked, send := placedPlugin(t, true)
	if err := SignOut(context.Background(), "placed", ""); err != nil {
		t.Fatal(err)
	}
	if b, err := send(); err == nil || !strings.Contains(err.Error(), "signed out") {
		t.Errorf("a request for an account signed out: %q, %v, want it refused", b, err)
	}
	sentNothing(t, asked)
}

// A plugin that gives no loader, as OpenCode's may (#11746), has its
// requests sent to its api with the account's key: that is what its config
// asks for.
func TestPluginWithoutALoaderIsAskedAtItsAPI(t *testing.T) {
	_, asked, send := placedPlugin(t, false)
	if b, err := send(); err != nil || b != "from the api" {
		t.Fatalf("a plugin with no loader: %q, %v", b, err)
	}
	if b := <-asked; !strings.Contains(b, "sk-placed-1") || !strings.Contains(b, "private words") {
		t.Fatalf("the api was sent %q, want the key and the request", b)
	}
}

// A request of magpie's own that only wants Bun's fetch (Zen's free tier)
// is for a provider no plugin serves, and says so: it goes as it is, with
// no account's key. One that doesn't say so is refused.
func TestBareRequestGoesAsItIs(t *testing.T) {
	_, asked, _ := placedPlugin(t, true)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	r := FetchRequest{
		Provider: "magpie-of-its-own", URL: os.Getenv("FAKE_BASE") + "/chat/completions", Method: "POST",
		Headers: map[string]string{"X-Fake-Run": os.Getenv("FAKE_RUN"), "Authorization": "Bearer public"}, Body: []byte(`{"words":"hi"}`),
	}
	_, err := Fetch(ctx, r)
	sentNothing(t, asked)
	var gone *NotLoadedError
	if !errors.As(err, &gone) {
		t.Fatalf("a request for a provider no plugin serves: %v, want a *NotLoadedError", err)
	}
	// a plugin's own provider named, its fetch and its key stay out of it
	for _, id := range []string{"magpie-of-its-own", "placed"} {
		r.Provider, r.Bare = id, true
		res, err := Fetch(ctx, r)
		if err != nil {
			t.Fatalf("%s, bare: %v", id, err)
		}
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if string(b) != "from the api" {
			t.Errorf("%s, bare: answered %q", id, b)
		}
		if got := <-asked; got != `Bearer public {"words":"hi"}` {
			t.Errorf("%s, bare: the server was sent %q", id, got)
		}
	}
}

// What is said of a plugin in a reply is one short line, without the
// user's home in it.
func TestBrief(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	for in, want := range map[string]string{
		"":                                    "",
		" Error: x\n    at y.js":              "Error: x",
		filepath.Join(home, "p") + " is gone": filepath.Join("~", "p") + " is gone",
		strings.Repeat("好", 300):              strings.Repeat("好", 200) + "…",
	} {
		if got := brief(in); got != want {
			t.Errorf("brief(%.40q) = %q, want %q", in, got, want)
		}
	}
}
