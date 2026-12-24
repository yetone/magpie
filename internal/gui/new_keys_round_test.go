package gui

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// #9997's other half: keys added, or a provider saved with a new one, read
// each new key's own list beside the provider's, so sixteen keys were asked
// at once, each new one twice, and a vendor that answered 429 went on being
// asked. Through the GUI's own routes: every key is asked once, eight at
// once at most, and none beyond them once the vendor says too many.
func TestKeysAddedAreAskedOnceInOneRound(t *testing.T) {
	sandboxHome(t)
	var mu sync.Mutex
	in, most, limited := 0, 0, false
	asked := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		key := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		mu.Lock()
		asked[key]++
		in++
		most = max(most, in)
		no := limited
		mu.Unlock()
		time.Sleep(30 * time.Millisecond)
		mu.Lock()
		in--
		mu.Unlock()
		if no {
			http.Error(rw, `{"error":{"message":"slow down"}}`, http.StatusTooManyRequests)
			return
		}
		list := `{"id":"m1"}`
		if key == "sk-first" {
			list += `,{"id":"m2"}`
		}
		_, _ = rw.Write([]byte(`{"data":[` + list + `]}`))
	}))
	t.Cleanup(srv.Close)
	mux := http.NewServeMux()
	providerRoutes(mux, nil)
	// post answers how often each key was asked for its list by it
	post := func(path, body string) map[string]int {
		t.Helper()
		mu.Lock()
		asked, most = map[string]int{}, 0
		mu.Unlock()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", path, strings.NewReader(body)))
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
		mu.Lock()
		defer mu.Unlock()
		if most > 8 {
			t.Errorf("%s: %d keys asked at once, want 8 at most", path, most)
		}
		return asked
	}
	keys := func(name string, n int) string {
		var out []string
		for i := range n {
			out = append(out, fmt.Sprintf("sk-%s-%02d", name, i))
		}
		return strings.Join(out, `\n`)
	}
	once := func(what string, got map[string]int, want int) {
		t.Helper()
		if len(got) != want {
			t.Errorf("%s: %d keys asked, want %d", what, len(got), want)
		}
		for k, n := range got {
			if n != 1 {
				t.Errorf("%s: %s asked %d times", what, k, n)
			}
		}
	}
	saved := func() *provider.Provider {
		t.Helper()
		p, err := provider.Find("relay")
		if err != nil {
			t.Fatal(err)
		}
		return p
	}

	post("/api/provider/save", `{"id":"relay","name":"Relay","chat":"`+srv.URL+`/v1","key":"sk-first","new":true}`)
	once("keys pasted", post("/api/keys/import", `{"id":"relay","key":"`+keys("a", 20)+`"}`), 21)
	for i := range 20 {
		if got := saved().AccountModels[provider.KeyID(fmt.Sprintf("sk-a-%02d", i))]; len(got) != 1 || got[0] != "m1" {
			t.Errorf("key %d pasted has %v, want its own list", i, got)
		}
	}
	once("a key added", post("/api/keys/add", `{"id":"relay","key":"sk-b"}`), 22)

	// a new first key in the editor
	got := post("/api/provider/save", `{"id":"relay","from":"relay","name":"Relay","chat":"`+srv.URL+`/v1","key":"sk-c"}`)
	once("the first key replaced", got, len(saved().KeysOn()))
	if got["sk-c"] != 1 {
		t.Errorf("the first key given was asked %d times", got["sk-c"])
	}

	// the vendor says too many: the keys are kept, and nothing more is asked
	mu.Lock()
	limited = true
	mu.Unlock()
	had := len(saved().KeysOn())
	once("keys pasted at a vendor that answers 429", post("/api/keys/import", `{"id":"relay","key":"`+keys("d", 20)+`"}`), 8)
	if n := len(saved().KeysOn()); n != had+20 {
		t.Errorf("%d keys on after the import, want %d", n, had+20)
	}
	once("the first key replaced at a vendor that answers 429",
		post("/api/provider/save", `{"id":"relay","from":"relay","name":"Relay","chat":"`+srv.URL+`/v1","key":"sk-e"}`), 8)
}
