package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

// A provider's budgets through the GUI's own routes (#1410):
// provider/budget sets a period's, null takes it off, and an amount of 0
// or below is refused rather than taken for off. /api/providers lists
// each with what was spent, when it renews, and held once it is spent.
func TestBudgetRoutes(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("APPDATA", filepath.Join(h, "AppData"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(h, ".data"))
	s := settings.Load()
	s.ModelPrices = map[string]settings.ModelPrice{"ds/m1": {Input: new(1.0), Output: new(1.0), CacheRead: new(0.0), CacheWrite: new(0.0)}}
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	providerRoutes(mux, nil)
	call := func(path, body string) int {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", path, strings.NewReader(body)))
		return w.Code
	}
	type listedBudget struct {
		USD    float64   `json:"usd"`
		Period string    `json:"period"`
		Spent  float64   `json:"spent"`
		Reset  time.Time `json:"reset"`
		Held   bool      `json:"held"`
	}
	listed := func() []listedBudget {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/providers", nil))
		var out struct {
			Providers []struct {
				ID      string         `json:"id"`
				Budgets []listedBudget `json:"budgets"`
			} `json:"providers"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		for _, p := range out.Providers {
			if p.ID == "ds" {
				return p.Budgets
			}
		}
		t.Fatal("ds not listed")
		return nil
	}
	if c := call("/api/provider/save", `{"id":"ds","name":"DeepSeek","chat":"http://127.0.0.1:1/v1","key":"sk-a","models":["m1"],"new":true}`); c != 200 {
		t.Fatal("save", c)
	}
	if c := call("/api/provider/budget", `{"id":"ds","period":"day","spend":{"usd":5}}`); c != 200 {
		t.Fatal("set", c)
	}
	usage.Append(usage.Record{Time: time.Now(), Agent: "codex", Provider: "ds", Model: "m1", Input: 2e6, Status: 200})
	if bs := listed(); len(bs) != 1 || bs[0].USD != 5 || bs[0].Period != "day" || bs[0].Spent < 2-1e-9 || bs[0].Spent > 2+1e-9 || bs[0].Held || !bs[0].Reset.After(time.Now()) {
		t.Fatalf("under: %+v", bs)
	}
	if c := call("/api/provider/budget", `{"id":"ds","period":"week","spend":{"usd":1.5}}`); c != 200 {
		t.Fatal("week", c)
	}
	if bs := listed(); len(bs) != 2 || bs[1].Period != "week" || !bs[1].Held || bs[0].Held {
		t.Fatalf("a week's spent: %+v", bs)
	}
	for _, bad := range []string{`{"id":"ds","period":"day","spend":{"usd":-1}}`, `{"id":"ds","period":"day","spend":{"usd":0}}`, `{"id":"ds","period":"year","spend":{"usd":1}}`, `{"id":"codex","period":"day","spend":{"usd":1}}`} {
		if c := call("/api/provider/budget", bad); c == 200 {
			t.Fatalf("%s taken", bad)
		}
	}
	if bs := listed(); len(bs) != 2 || bs[0].USD != 5 {
		t.Fatalf("a refused budget changed them: %+v", bs)
	}
	if c := call("/api/provider/budget", `{"id":"ds","period":"week","spend":null}`); c != 200 {
		t.Fatal("off", c)
	}
	if bs := listed(); len(bs) != 1 || bs[0].Period != "day" {
		t.Fatalf("off: %+v", bs)
	}
}

// A budget of tokens through the same route (vkbr8958's mail): tokens:
// true sets the period's budget of tokens beside its money one, listed
// with the tokens used of it (a model with no price counted too), held
// once they reach it; null with tokens takes off only that one, and a
// count of 0 or a money amount sent with it is refused.
func TestBudgetRoutesTokens(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("APPDATA", filepath.Join(h, "AppData"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(h, ".data"))
	mux := http.NewServeMux()
	providerRoutes(mux, nil)
	call := func(path, body string) int {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", path, strings.NewReader(body)))
		return w.Code
	}
	type listedBudget struct {
		USD        float64 `json:"usd"`
		Tokens     int64   `json:"tokens"`
		CacheReads bool    `json:"cacheReads"`
		Period     string  `json:"period"`
		Used       int64   `json:"used"`
		Held       bool    `json:"held"`
	}
	listed := func() []listedBudget {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/providers", nil))
		var out struct {
			Providers []struct {
				ID      string         `json:"id"`
				Budgets []listedBudget `json:"budgets"`
			} `json:"providers"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		for _, p := range out.Providers {
			if p.ID == "ds" {
				return p.Budgets
			}
		}
		t.Fatal("ds not listed")
		return nil
	}
	if c := call("/api/provider/save", `{"id":"ds","name":"DeepSeek","chat":"http://127.0.0.1:1/v1","key":"sk-a","models":["m1"],"new":true}`); c != 200 {
		t.Fatal("save", c)
	}
	if c := call("/api/provider/budget", `{"id":"ds","period":"day","spend":{"usd":5}}`); c != 200 {
		t.Fatal("money", c)
	}
	if c := call("/api/provider/budget", `{"id":"ds","period":"day","tokens":true,"spend":{"tokens":1000}}`); c != 200 {
		t.Fatal("tokens", c)
	}
	usage.Append(usage.Record{Time: time.Now(), Agent: "codex", Provider: "ds", Model: "m1", Input: 600, Output: 100, CacheRead: 5000, Status: 200})
	bs := listed()
	if len(bs) != 2 || bs[0].USD != 5 || bs[1].Tokens != 1000 || bs[1].Used != 700 || bs[1].Held || bs[1].Period != "day" {
		t.Fatalf("under: %+v", bs)
	}
	if c := call("/api/provider/budget", `{"id":"ds","period":"day","tokens":true,"spend":{"tokens":1000,"cacheReads":true}}`); c != 200 {
		t.Fatal("cache reads", c)
	}
	if bs := listed(); len(bs) != 2 || !bs[1].CacheReads || bs[1].Used != 5700 || !bs[1].Held || bs[0].USD != 5 {
		t.Fatalf("with cache reads: %+v", bs)
	}
	for _, bad := range []string{`{"id":"ds","period":"day","tokens":true,"spend":{"tokens":0}}`, `{"id":"ds","period":"day","tokens":true,"spend":{"tokens":-5}}`, `{"id":"ds","period":"day","tokens":true,"spend":{"tokens":100,"usd":1}}`, `{"id":"ds","period":"day","spend":{"usd":1,"cacheReads":true}}`} {
		if c := call("/api/provider/budget", bad); c == 200 {
			t.Fatalf("%s taken", bad)
		}
	}
	if bs := listed(); len(bs) != 2 || bs[0].USD != 5 || bs[1].Tokens != 1000 {
		t.Fatalf("a refused budget changed them: %+v", bs)
	}
	if c := call("/api/provider/budget", `{"id":"ds","period":"day","tokens":true,"spend":null}`); c != 200 {
		t.Fatal("off", c)
	}
	if bs := listed(); len(bs) != 1 || bs[0].USD != 5 || bs[0].Tokens != 0 {
		t.Fatalf("tokens off took the money one: %+v", bs)
	}
}
