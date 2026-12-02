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

// A key's menu (infiniter on Discord) posts keys/off with hours: the key
// is off until then, and its row says when; with no hours it is off until
// turned on again, as before.
func TestKeyOffForHours(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	mux := http.NewServeMux()
	providerRoutes(mux, nil)
	post := func(path, body string) (int, string) {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", path, strings.NewReader(body)))
		return w.Code, w.Body.String()
	}
	if code, body := post("/api/provider/save", `{"id":"relay","name":"Relay","chat":"http://127.0.0.1:1/v1","key":"sk-a, sk-b, sk-c","new":true}`); code != 200 {
		t.Fatalf("save: %d %s", code, body)
	}
	before := time.Now()
	if code, body := post("/api/keys/off", `{"id":"relay","ref":"`+provider.KeyID("sk-b")+`","hours":24}`); code != 200 {
		t.Fatalf("off for a day: %d %s", code, body)
	}
	if code, body := post("/api/keys/off", `{"id":"relay","ref":"`+provider.KeyID("sk-c")+`"}`); code != 200 {
		t.Fatalf("off: %d %s", code, body)
	}
	p, err := provider.Find("relay")
	if err != nil {
		t.Fatal(err)
	}
	ks := map[string]provider.KeyInfo{}
	for _, k := range p.KeyList() {
		ks[k.ID] = k
	}
	b := ks[provider.KeyID("sk-b")]
	if b.On || b.OffUntil == nil || b.OffUntil.Before(before.Add(24*time.Hour).Truncate(time.Second)) || b.OffUntil.After(time.Now().Add(24*time.Hour)) {
		t.Fatalf("a day: %+v", b)
	}
	if c := ks[provider.KeyID("sk-c")]; c.On || c.OffUntil != nil {
		t.Fatalf("until turned on: %+v", c)
	}
	// what the row reads
	j, _ := json.Marshal(b)
	if !strings.Contains(string(j), `"offUntil":"`) {
		t.Fatalf("row json %s", j)
	}
}
