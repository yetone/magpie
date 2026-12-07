package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// A provider on this computer's loopback shows Only on this device ticked
// (A11enChanne1 on X), unticking it syncs it, and an editor save keeps
// that choice.
func TestLoopbackProviderShowsThisDevice(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	if err := provider.Save(provider.Provider{ID: "ollama", Name: "Ollama", Chat: "http://localhost:11434/v1", Models: []string{"qwen3"}}); err != nil {
		t.Fatal(err)
	}
	get := func() provider.Provider {
		t.Helper()
		p, err := provider.Find("ollama")
		if err != nil {
			t.Fatal(err)
		}
		return *p
	}
	if !providerInfo(get(), nil).ThisDevice {
		t.Fatal("a loopback provider doesn't show as kept here")
	}
	mux := http.NewServeMux()
	providerRoutes(mux, nil)
	post := func(action string, body any) {
		t.Helper()
		b, _ := json.Marshal(body)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/provider/"+action, strings.NewReader(string(b))))
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", action, w.Code, w.Body)
		}
	}
	post("thisdevice", map[string]any{"id": "ollama", "thisDevice": false})
	if p := get(); providerInfo(p, nil).ThisDevice || !p.SyncLocal {
		t.Fatalf("unticked, still kept here: %+v", p)
	}
	post("save", map[string]any{"id": "ollama", "name": "Ollama", "chat": "http://localhost:11434/v1"})
	if p := get(); p.OnThisDevice() {
		t.Fatalf("an editor save kept it here again: %+v", p)
	}
}
