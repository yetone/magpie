package gui

// The editor's Fetch the model list (axelburks on Discord): unticked, it is
// saved as listOff and kept by a save that doesn't name it; the card says
// so, and serves the ids added alone, not the list fetched before.

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

func TestProviderSaveListOff(t *testing.T) {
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
			t.Fatalf("%d %s", w.Code, w.Body)
		}
	}
	card := func() (off, takes bool, models []string) {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/providers", nil))
		var got struct {
			Providers []struct {
				ID           string `json:"id"`
				ListOff      bool   `json:"listOff"`
				TakesListOff bool   `json:"takesListOff"`
				Models       []struct {
					ID string `json:"id"`
				} `json:"models"`
			} `json:"providers"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		for _, p := range got.Providers {
			if p.ID == "ark" {
				for _, m := range p.Models {
					models = append(models, m.ID)
				}
				return p.ListOff, p.TakesListOff, models
			}
		}
		t.Fatal("ark not listed")
		return
	}

	const chat = "http://127.0.0.1:1/api/v3"
	post(`{"id":"ark","name":"Ark","key":"ark-k","chat":"` + chat + `","new":true}`)
	if err := catalog.SaveLive("ark", chat, []catalog.Model{{ID: "doubao-seed-2-0"}, {ID: "glm-5"}}); err != nil {
		t.Fatal(err)
	}
	if off, takes, ms := card(); off || !takes || !slices.Contains(ms, "doubao-seed-2-0") {
		t.Fatalf("before: off %v takes %v models %v", off, takes, ms)
	}
	post(`{"id":"ark","from":"ark","name":"Ark","key":"","chat":"` + chat + `","models":["ep-20261108-abcde"],"listOff":true,"headers":{}}`)
	if off, _, ms := card(); !off || !slices.Equal(ms, []string{"ep-20261108-abcde"}) {
		t.Fatalf("off: %v models %v", off, ms)
	}
	// a save that doesn't name it (another editor's) keeps it
	post(`{"id":"ark","from":"ark","name":"Ark","key":"","chat":"` + chat + `","models":["ep-20261108-abcde"],"headers":{}}`)
	if off, _, _ := card(); !off {
		t.Fatal("a save that didn't name it turned the list back on")
	}
	post(`{"id":"ark","from":"ark","name":"Ark","key":"","chat":"` + chat + `","models":["ep-20261108-abcde"],"listOff":false,"headers":{}}`)
	if off, _, ms := card(); off || !slices.Contains(ms, "doubao-seed-2-0") {
		t.Fatalf("on again: off %v models %v", off, ms)
	}
}

// A list re-enabled in the editor can be inspected before Save (#11022).
// An older client omitting the tick must still respect the saved opt-out.
func TestProviderModelsDraftList(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	var hits atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"object":"list","data":[{"id":"preview-model","object":"model"}]}`)
	}))
	defer up.Close()
	const id = "relay"
	if err := provider.Save(provider.Provider{ID: id, Name: "Relay", Key: "test", Responses: up.URL + "/v1", ListOff: true, Models: []string{"manual"}}); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	providerRoutes(mux, nil)
	fetch := func(body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/provider/models", strings.NewReader(body)))
		return w
	}
	for _, body := range []string{`{"id":"relay","typed":true}`, `{"id":"relay","listOff":false}`, `{"id":"relay","typed":true,"listOff":true}`} {
		if w := fetch(body); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), provider.ErrListOff.Error()) || hits.Load() != 0 {
			t.Fatalf("%s: %d %s, hits %d", body, w.Code, w.Body, hits.Load())
		}
	}
	w := fetch(`{"id":"relay","typed":true,"listOff":false}`)
	if w.Code != 200 || hits.Load() == 0 {
		t.Fatalf("preview: %d %s, hits %d", w.Code, w.Body, hits.Load())
	}
	var got struct{ Preview []struct{ ID string } }
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || len(got.Preview) != 1 || got.Preview[0].ID != "preview-model" {
		t.Fatalf("preview: %s", w.Body)
	}
	p, err := provider.Find(id)
	if err != nil || !p.ListOff || !slices.Equal(p.Models, []string{"manual"}) {
		t.Fatalf("preview changed saved provider, err=%v", err)
	}
}
