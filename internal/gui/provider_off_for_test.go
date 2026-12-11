package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// A provider's switch (KaCli Core H on Discord) posts provider/off with
// hours: it is off until then, its row says when, and a save from its
// editor keeps the time; on, or off with no hours, it keeps none.
func TestProviderOffForHours(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	mux := http.NewServeMux()
	providerRoutes(mux, nil)
	do := func(method, path, body string) (int, string) {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
		return w.Code, w.Body.String()
	}
	if code, body := do("POST", "/api/provider/save", `{"id":"relay","name":"Relay","chat":"http://127.0.0.1:1/v1","key":"sk-a","new":true}`); code != 200 {
		t.Fatalf("save: %d %s", code, body)
	}
	before := time.Now()
	if code, body := do("POST", "/api/provider/off", `{"id":"relay","hours":1}`); code != 200 {
		t.Fatalf("off for an hour: %d %s", code, body)
	}
	until := func() (bool, *time.Time) {
		t.Helper()
		p, err := provider.Find("relay")
		if err != nil {
			t.Fatal(err)
		}
		return p.Off, p.OffUntilAt()
	}
	off, at := until()
	if !off || at == nil || at.Before(before.Add(time.Hour).Truncate(time.Second)) || at.After(time.Now().Add(time.Hour)) {
		t.Fatalf("an hour: off %v until %v", off, at)
	}
	// what the row reads
	_, list := do("GET", "/api/providers", "")
	var got struct {
		Providers []struct {
			ID       string     `json:"id"`
			Off      bool       `json:"off"`
			OffUntil *time.Time `json:"offUntil"`
		} `json:"providers"`
	}
	if err := json.Unmarshal([]byte(list), &got); err != nil {
		t.Fatal(err)
	}
	seen := false
	for _, p := range got.Providers {
		if p.ID == "relay" {
			seen = true
			if !p.Off || p.OffUntil == nil || !p.OffUntil.Equal(*at) {
				t.Fatalf("row: off %v until %v", p.Off, p.OffUntil)
			}
		}
	}
	if !seen {
		t.Fatalf("no row for relay in %s", list)
	}
	// its editor saved: the time stays
	if code, body := do("POST", "/api/provider/save", `{"id":"relay","name":"Relay 2","chat":"http://127.0.0.1:1/v1","key":"sk-a"}`); code != 200 {
		t.Fatalf("resave: %d %s", code, body)
	}
	if off, at2 := until(); !off || at2 == nil || !at2.Equal(*at) {
		t.Fatalf("after a save: off %v until %v", off, at2)
	}
	// off with no hours: until switched on
	if code, body := do("POST", "/api/provider/off", `{"id":"relay"}`); code != 200 {
		t.Fatalf("off: %d %s", code, body)
	}
	if off, at := until(); !off || at != nil {
		t.Fatalf("until switched on: off %v until %v", off, at)
	}
	if code, body := do("POST", "/api/provider/on", `{"id":"relay"}`); code != 200 {
		t.Fatalf("on: %d %s", code, body)
	}
	if off, at := until(); off || at != nil {
		t.Fatalf("on: off %v until %v", off, at)
	}
}
