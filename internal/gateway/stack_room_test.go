package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"runtime/debug"
	"strings"
	"testing"
	"unsafe"

	"github.com/yetone/magpie/internal/provider"
)

// where is the address of a local of its caller's stack: another one once
// the stack was made anew, which copies it.
//
//go:noinline
func where() uintptr {
	var b byte
	return uintptr(unsafe.Pointer(&b))
}

// deeper calls f 16 KB further down the stack: the room that is left for
// what a request here doesn't do.
//
//go:noinline
func deeper(f func()) {
	var room [16 << 10]byte
	f()
	runtime.KeepAlive(&room)
}

// A request's stack is made once, before there is anything on it: nothing
// it does after that moves it. Without withStack it was made anew four
// times a request.
func TestARequestsStackIsMadeOnce(t *testing.T) {
	if raceOn {
		t.Skip("-race's frames are larger")
	}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "data: {\"id\":\"1\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"hi\"}}]}\n\n"+
			"data: {\"id\":\"1\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":3,\"completion_tokens\":1}}\n\ndata: [DONE]\n\n")
	}))
	defer up.Close()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	if err := provider.Save(provider.Provider{ID: "up", Name: "Up", Key: "k", Chat: up.URL + "/v1", Models: []string{"m"}}); err != nil {
		t.Fatal(err)
	}
	s := New()
	defer debug.SetGCPercent(debug.SetGCPercent(-1)) // a collection makes a stack smaller, which moves it too
	inner := s.Handler()
	made := make(chan bool, 1)
	seen := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		before := where()
		deeper(func() { inner.ServeHTTP(w, r) })
		made <- where() != before
	})
	srv := httptest.NewServer(withStack(seen))
	defer srv.Close()
	// each on a connection of its own, so on a new stack, after one that
	// reads what is kept from then on and goes further down than the others
	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}
	for i := range 4 {
		res, err := client.Post(srv.URL+"/v1/chat/completions", "application/json", strings.NewReader(`{"model":"up/m","stream":true,"messages":[{"role":"user","content":"hello"}]}`))
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if !strings.Contains(string(b), "hi") {
			t.Fatalf("answered %s", b)
		}
		if <-made && i > 0 {
			t.Errorf("request %d made its stack anew", i)
		}
	}
}
