package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// The editor's save sets how many requests each of a provider's keys or
// accounts sends in a window (CryptoSarom on X), shows it in the
// providers' state, keeps it when a save leaves it out, takes 0 or null
// for none, and refuses half of one and one out of range, writing nothing.
func TestRequestWindowSave(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	if err := provider.Save(provider.Provider{ID: "or", Name: "OpenRouter", Chat: "https://example.invalid/v1", Key: "k"}); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	providerRoutes(mux, nil)
	post := func(body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/provider/save", strings.NewReader(body)))
		return w
	}
	const base = `{"id":"or","name":"OpenRouter","chat":"https://example.invalid/v1"`
	took := func(body string, n, minutes int) {
		t.Helper()
		if w := post(body); w.Code != 200 {
			t.Fatalf("%s: %d %s", body, w.Code, w.Body)
		}
		p, err := provider.Find("or")
		if err != nil {
			t.Fatal(err)
		}
		if p.WindowRequests != n || p.WindowMinutes != minutes {
			t.Fatalf("%s: saved %d in %d minutes, want %d in %d", body, p.WindowRequests, p.WindowMinutes, n, minutes)
		}
	}
	file := func() string {
		t.Helper()
		b, err := os.ReadFile(provider.Path())
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	refused := func(bodies ...string) {
		t.Helper()
		was := file()
		for _, body := range bodies {
			if w := post(body); w.Code == 200 {
				t.Errorf("%s taken", body)
			}
		}
		if file() != was {
			t.Fatalf("a refused save wrote: %s", file())
		}
	}
	// without one: nothing of it in the file, half of one refused
	took(base+`}`, 0, 0)
	if strings.Contains(file(), "window") {
		t.Fatalf("a save that sets none wrote one: %s", file())
	}
	refused(base+`,"windowRequests":100}`, base+`,"windowMinutes":300}`, base+`,"windowRequests":100,"windowMinutes":0}`,
		`{"new":true,"id":"two","name":"Two","chat":"https://two.invalid/v1","key":"k","windowRequests":100}`)

	took(base+`,"windowRequests":100,"windowMinutes":300}`, 100, 300)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/providers", nil))
	var state providersJSON
	if err := json.Unmarshal(w.Body.Bytes(), &state); err != nil {
		t.Fatal(err)
	}
	shown := false
	for _, q := range state.Providers {
		shown = shown || q.ID == "or" && q.WindowRequests == 100 && q.WindowMinutes == 300
	}
	if !shown {
		t.Fatalf("not shown: %s", w.Body)
	}
	// a form from before it, and one that changes half of it
	took(base+`,"maxRPM":5}`, 100, 300)
	took(base+`,"windowRequests":50}`, 50, 300)
	took(base+`,"windowMinutes":30}`, 50, 30)
	refused(base+`,"windowRequests":0,"windowMinutes":30}`, base+`,"windowRequests":50,"windowMinutes":0}`, base+`,"windowRequests":null}`,
		base+`,"windowRequests":-1,"windowMinutes":30}`, base+`,"windowRequests":10001,"windowMinutes":30}`, base+`,"windowRequests":2.5}`,
		base+`,"windowRequests":"x"}`, base+`,"windowMinutes":-1}`, base+`,"windowMinutes":10081}`, base+`,"windowMinutes":"5h"}`)
	took(base+`,"windowRequests":10000,"windowMinutes":10080}`, 10000, 10080)
	took(base+`,"windowRequests":0,"windowMinutes":0}`, 0, 0)
	took(base+`,"windowRequests":2,"windowMinutes":1}`, 2, 1)
	took(base+`,"windowRequests":null,"windowMinutes":null}`, 0, 0)
	if strings.Contains(file(), "window") {
		t.Fatalf("turned off, it is still in the file: %s", file())
	}
}
