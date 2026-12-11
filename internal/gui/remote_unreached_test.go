package gui

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// EKvan on Discord: a Remote magpie this computer couldn't connect to
// failed later, in Go's words only. Saving one now tells the GUI how the
// connection failed, with the host and port, for the editor to say what to
// check on that computer; and Fetch models says it after Go's words.
func TestSaveRemoteMagpieUnreachedSaysHow(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("APPDATA", filepath.Join(h, "AppData"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(h, ".data"))
	t.Cleanup(provider.SeekHere(nil)) // no look around a real network
	if c, err := net.Dial("tcp", "127.0.0.1:1"); err == nil {
		c.Close()
		t.Skip("something listens on port 1 here")
	}
	mux := http.NewServeMux()
	providerRoutes(mux, nil)
	do := func(path, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", path, strings.NewReader(body)))
		return w
	}

	w := do("/api/provider/save", `{"id":"mini","name":"Mini","preset":"remote-magpie","chat":"http://127.0.0.1:1/v1","responses":"http://127.0.0.1:1/v1","anthropic":"http://127.0.0.1:1","key":"sk-magpie-mini","new":true}`)
	if w.Code != 200 {
		t.Fatalf("save: %d %s", w.Code, w.Body)
	}
	var r struct {
		Unreached *provider.RemoteReach `json:"unreached"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &r); err != nil {
		t.Fatal(err)
	}
	if r.Unreached == nil || *r.Unreached != (provider.RemoteReach{Kind: provider.UnreachRefused, Host: "127.0.0.1", Port: "1"}) {
		t.Fatalf("save said %+v, not refused at 127.0.0.1 port 1: %s", r.Unreached, w.Body)
	}

	w = do("/api/provider/models", `{"id":"mini"}`)
	// the refusal is Go's to word: "connection refused" on macOS and Linux,
	// "connectex: … actively refused it" on Windows (#9756). What magpie
	// adds is the same on both.
	if w.Code == 200 || !strings.Contains(w.Body.String(), "nothing on 127.0.0.1 takes connections on port 1") {
		t.Fatalf("Fetch models: %d %s", w.Code, w.Body)
	}
	if provider.RemoteUnreach(errors.New(w.Body.String())) != provider.UnreachRefused {
		t.Fatalf("Fetch models doesn't say the connection was refused: %s", w.Body)
	}
}
