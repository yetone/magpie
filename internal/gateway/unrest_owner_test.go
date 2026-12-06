package gateway

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func plantRest(key string) {
	restingUntil.Lock()
	restingUntil.m[key] = time.Now().Add(115 * time.Hour)
	restingUntil.Unlock()
}

func restKept(key string) bool {
	restingUntil.Lock()
	defer restingUntil.Unlock()
	_, ok := restingUntil.m[key]
	return ok
}

// A magpie window beside `magpie serve` shows the serving magpie's rests,
// and its Try now lifts them there (mayne_wong on X: it answered 400, and
// the account waited for a restart). Only a program on this computer asks:
// a lifted rest spends the account's next request.
func TestUnrestAskedFromThisComputerAlone(t *testing.T) {
	fresh(t)
	h := New().Handler()
	const key = "agy-cli@a@example.com"
	ask := func(edit func(r *http.Request)) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", UnrestPath, strings.NewReader(`{"key":"`+key+`"}`))
		r.RemoteAddr, r.Host = "127.0.0.1:50123", "127.0.0.1:3425"
		if edit != nil {
			edit(r)
		}
		h.ServeHTTP(w, r)
		return w
	}

	plantRest(key)
	if w := ask(nil); w.Code != 200 || !strings.Contains(w.Body.String(), `"lifted":true`) {
		t.Fatalf("a program here: %d %s", w.Code, w.Body)
	}
	if restKept(key) {
		t.Fatal("the rest is still kept after it was lifted")
	}

	for name, edit := range map[string]func(r *http.Request){
		"another machine": func(r *http.Request) { r.RemoteAddr = "192.168.0.9:50123" },
		"a proxy here":    func(r *http.Request) { r.Header.Set("X-Forwarded-For", "203.0.113.7") },
		"a web page":      func(r *http.Request) { r.Header.Set("Origin", "http://127.0.0.1:3425") },
		"a browser":       func(r *http.Request) { r.Header.Set("User-Agent", "Mozilla/5.0") },
		"a rebound name":  func(r *http.Request) { r.Host = "evil.example:3425" },
	} {
		plantRest(key)
		if w := ask(edit); w.Code != http.StatusForbidden {
			t.Errorf("%s lifted a rest: %d %s", name, w.Code, w.Body)
		}
		if !restKept(key) {
			t.Errorf("%s lifted the rest", name)
		}
	}
}

// OwnerUnrest reaches the magpie serving the gateway's address, and says
// why when it can't, never a bare "nothing to lift".
func TestOwnerUnrestReachesTheServingMagpie(t *testing.T) {
	fresh(t)
	srv := httptest.NewServer(New().Handler())
	defer srv.Close()
	t.Setenv("MAGPIE_ADDR", strings.TrimPrefix(srv.URL, "http://"))

	const key = "agy-cli@a@example.com"
	plantRest(key)
	if lifted, err := OwnerUnrest(context.Background(), key, false); err != nil || !lifted {
		t.Fatalf("lifted %v, %v", lifted, err)
	}
	if restKept(key) {
		t.Fatal("the serving magpie still keeps the rest")
	}
	if lifted, err := OwnerUnrest(context.Background(), key, false); err != nil || lifted {
		t.Fatalf("no rest left: lifted %v, %v", lifted, err)
	}

	// a replaced key lifts its models' rests too
	plantRest(key + "/gemini-3-pro")
	plantRest(key)
	if lifted, err := OwnerUnrest(context.Background(), key, true); err != nil || !lifted {
		t.Fatalf("all: lifted %v, %v", lifted, err)
	}
	if restKept(key) || restKept(key+"/gemini-3-pro") {
		t.Fatal("a rest of the key's was kept")
	}

	old := httptest.NewServer(http.NotFoundHandler())
	defer old.Close()
	t.Setenv("MAGPIE_ADDR", strings.TrimPrefix(old.URL, "http://"))
	if _, err := OwnerUnrest(context.Background(), key, false); err == nil || !strings.Contains(err.Error(), "older version") {
		t.Fatalf("an older magpie: %v", err)
	}

	gone := httptest.NewServer(http.NotFoundHandler())
	addr := strings.TrimPrefix(gone.URL, "http://")
	gone.Close()
	t.Setenv("MAGPIE_ADDR", addr)
	if _, err := OwnerUnrest(context.Background(), key, false); err == nil || !strings.Contains(err.Error(), "no magpie answers") {
		t.Fatalf("nothing serving: %v", err)
	}

	t.Setenv("MAGPIE_ADDR", "192.168.0.9:3425")
	if _, err := OwnerUnrest(context.Background(), key, false); err == nil || !strings.Contains(err.Error(), "not on this computer's loopback") {
		t.Fatalf("another host: %v", err)
	}
}
