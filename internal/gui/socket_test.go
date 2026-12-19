package gui

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// #5781: a provider's Socket, set with `magpie provider set <id>
// socket=on`, opens in the editor as set, a Save that leaves it out keeps
// it, and the editor's tick saves it either way.
func TestProviderSaveSocket(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	mux := http.NewServeMux()
	providerRoutes(mux, nil)
	post := func(body string) {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/provider/save", strings.NewReader(body)))
		if w.Code != 200 {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
	}
	info := func(id string) providerJSON {
		t.Helper()
		p, err := provider.Find(id)
		if err != nil {
			t.Fatal(err)
		}
		in := providerInfo(*p, nil)
		if in.Socket != p.Socket {
			t.Fatalf("%s: the editor is shown %q, saved %q", id, in.Socket, p.Socket)
		}
		return in
	}
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Key: "sk-r", Responses: "https://relay.example/v1", Socket: provider.SocketOn}); err != nil {
		t.Fatal(err)
	}
	if got := info("relay"); !got.TakesSocket || got.Socket != "on" {
		t.Fatalf("set on from the CLI: takes %v, shown %q", got.TakesSocket, got.Socket)
	}
	edit := `{"id":"relay","from":"relay","name":"Relay","key":"","responses":"https://relay.example/v1","models":[],"headers":{}`
	post(edit + `}`)
	if info("relay").Socket != "on" {
		t.Fatal("a Save that left it out dropped the CLI's on")
	}
	post(edit + `,"socket":""}`)
	if info("relay").Socket != "" {
		t.Fatal("unticked in the editor, still saved")
	}
	post(edit + `,"socket":"auto"}`)
	if info("relay").Socket != "auto" {
		t.Fatal("ticked in the editor, not saved auto")
	}
	// KawaiiZapic on X: OpenAI's own API goes over the socket unset, so
	// unticked there it is saved off, and ticked again unset
	if err := provider.Save(provider.Provider{ID: "oai", Name: "OpenAI", Key: "sk-o", Responses: "https://api.openai.com/v1"}); err != nil {
		t.Fatal(err)
	}
	oai := `{"id":"oai","from":"oai","name":"OpenAI","key":"","responses":"https://api.openai.com/v1","models":[],"headers":{}`
	post(oai + `,"socket":"off"}`)
	if info("oai").Socket != provider.SocketOff {
		t.Fatal("unticked on OpenAI's API, not saved off")
	}
	post(oai + `,"socket":""}`)
	if info("oai").Socket != "" {
		t.Fatal("ticked again on OpenAI's API, not saved unset")
	}
	post(`{"id":"chat","name":"Chat","key":"sk-c","chat":"https://chat.example/v1","icon":"generic","new":true}`)
	if info("chat").TakesSocket {
		t.Error("a provider without a Responses URL is offered the socket")
	}
}

func TestProviderSaveCodexSocketEntry(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"models":[]}`))
	}))
	t.Cleanup(up.Close)
	was := provider.CodexBase
	provider.CodexBase = up.URL + "/backend-api/codex"
	t.Cleanup(func() { provider.CodexBase = was })
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	dir := filepath.Join(home, ".codex")
	t.Setenv("CODEX_HOME", dir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "auth.json"), []byte(`{"auth_mode":"chatgpt","tokens":{"access_token":"socket-test","account_id":"acct-socket"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	providerRoutes(mux, nil)
	for _, c := range []struct{ value, want string }{{`"off"`, "off"}, {`null`, "off"}, {`"auto"`, "auto"}, {`"on"`, "on"}, {`"default"`, ""}} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/provider/save", strings.NewReader(`{"id":"codex","from":"codex","socket":`+c.value+`}`)))
		if w.Code != 200 {
			t.Errorf("socket=%s: %d %s", c.value, w.Code, w.Body.String())
			continue
		}
		p, err := provider.Find("codex")
		if err != nil {
			t.Fatal(err)
		}
		if in := providerInfo(*p, nil); in.Socket != c.want || !in.TakesSocket {
			t.Errorf("socket=%s after save: socket %q, takes %v", c.value, in.Socket, in.TakesSocket)
		}
	}
	for _, body := range []string{
		`{"id":"codex","from":"codex","socket":"sometimes"}`,
	} {
		before, err := os.ReadFile(provider.Path())
		if err != nil {
			t.Fatal(err)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/provider/save", strings.NewReader(body)))
		if w.Code < 400 {
			t.Errorf("unsupported socket accepted: %d %s", w.Code, w.Body.String())
		}
		after, err := os.ReadFile(provider.Path())
		if err != nil || string(before) != string(after) {
			t.Errorf("a rejected socket changed providers.json: %v", err)
		}
	}
}

func TestProviderSocketDefaultAndFallback(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	until := time.Now().Add(2 * time.Hour).UTC().Truncate(time.Second)
	was := socketFallbackOf
	socketFallbackOf = func(host string) (time.Time, string, bool) {
		switch host {
		case "opencode.ai", "api.openai.com", "chatgpt.com":
			return until, "404 Not Found", true
		}
		return time.Time{}, "", false
	}
	t.Cleanup(func() { socketFallbackOf = was })

	// Relay/OpenCode Go: default is off (HTTP only), so fallback shows only in auto.
	relayOff := provider.Provider{ID: "ocg", Name: "OpenCode Go", Key: "sk-1", Responses: "https://opencode.ai/zen/go/v1"}
	if got := providerInfo(relayOff, nil); got.SocketDefault || got.SocketFallback != nil {
		t.Fatalf("relay default: socketDefault=%v fallback=%+v, want false/nil", got.SocketDefault, got.SocketFallback)
	}
	relayAuto := relayOff
	relayAuto.Socket = provider.SocketAuto
	if got := providerInfo(relayAuto, nil); got.SocketDefault || got.SocketFallback == nil || got.SocketFallback.Reason != "404 Not Found" || !got.SocketFallback.Until.Equal(until) {
		t.Fatalf("relay auto: socketDefault=%v fallback=%+v", got.SocketDefault, got.SocketFallback)
	}
	relayOn := relayOff
	relayOn.Socket = provider.SocketOn
	if got := providerInfo(relayOn, nil); got.SocketFallback != nil {
		t.Fatalf("relay on should not report HTTP fallback hold: %+v", got.SocketFallback)
	}

	// OpenAI API: default is auto, so fallback shows under default and hides under off.
	oai := provider.Provider{ID: "openai", Name: "OpenAI", Key: "sk-2", Responses: "https://api.openai.com/v1"}
	if got := providerInfo(oai, nil); !got.SocketDefault || got.SocketFallback == nil || got.SocketFallback.Reason != "404 Not Found" {
		t.Fatalf("openai default: socketDefault=%v fallback=%+v", got.SocketDefault, got.SocketFallback)
	}
	oaiOff := oai
	oaiOff.Socket = provider.SocketOff
	if got := providerInfo(oaiOff, nil); !got.SocketDefault || got.SocketFallback != nil {
		t.Fatalf("openai off: socketDefault=%v fallback=%+v", got.SocketDefault, got.SocketFallback)
	}

	// Built-in ChatGPT (Codex): default is auto and uses CodexBase host.
	wasBase := provider.CodexBase
	provider.CodexBase = "https://chatgpt.com/backend-api/codex"
	t.Cleanup(func() { provider.CodexBase = wasBase })
	codex := provider.Provider{ID: "codex", Name: "Codex", Account: &provider.Account{Agent: "codex"}}
	if got := providerInfo(codex, nil); !got.TakesSocket || !got.SocketDefault || got.SocketFallback == nil || got.SocketFallback.Reason != "404 Not Found" {
		t.Fatalf("codex default: takes=%v default=%v fallback=%+v", got.TakesSocket, got.SocketDefault, got.SocketFallback)
	}
}
