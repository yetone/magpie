package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
)

// sidifensen1 on Discord: a key's "429 · quota used up since …" stayed
// after a model test on it answered, and after the key was removed and
// added again (its fingerprint is its value's, so the notice found it).
// The vendor here answers sk-b alone. A notice is shown for both keys.
func TestAnsweredTestLiftsTheKeysNotice(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	up := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer sk-b" {
			rw.WriteHeader(http.StatusTooManyRequests)
			_, _ = rw.Write([]byte(`{"error":{"message":"quota used up"}}`))
			return
		}
		rw.Header().Set("Content-Type", "application/json")
		_, _ = rw.Write([]byte(`{"choices":[{"message":{"content":"hi"}}]}`))
	}))
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Chat: up.URL + "/v1", Icon: "generic",
		Key: "sk-a", KeyName: "first", KeyProtocol: provider.Chat, Models: []string{"m"},
		Keys: []provider.KeyAccount{{Name: "second", Key: "sk-b", Protocol: provider.Chat}}}); err != nil {
		t.Fatal(err)
	}
	a, b := provider.KeyID("sk-a"), provider.KeyID("sk-b")
	noted := map[string]bool{"relay#" + a: true, "relay#" + b: true, "relay#" + b + "/m": true}
	wasOf, wasRest, wasLift := limitNoticeOf, keyRestOf, liftTested
	t.Cleanup(func() { limitNoticeOf, keyRestOf, liftTested = wasOf, wasRest, wasLift })
	limitNoticeOf = func(k string) (gateway.LimitNotice, bool) {
		return gateway.LimitNotice{Key: k, At: time.Now()}, noted[k]
	}
	keyRestOf = func(string) (gateway.Rest, bool) { return gateway.Rest{}, false }
	var lifted []string
	liftTested = func(keys []string) { lifted = append(lifted, keys...) }

	mux := http.NewServeMux()
	providerRoutes(mux, nil)
	ask := func(body map[string]any) {
		t.Helper()
		raw, _ := json.Marshal(body)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/provider/test", strings.NewReader(string(raw))))
		if w.Code != 200 {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
	}

	// pinned to sk-b, answered: its notice and its model's go
	ask(map[string]any{"id": "relay", "test": []string{"m"}, "account": b})
	if !slices.Equal(lifted, []string{"relay#" + b, "relay#" + b + "/m"}) {
		t.Fatalf("pinned to sk-b: lifted %v", lifted)
	}
	// pinned to sk-a, refused: nothing goes
	lifted = nil
	ask(map[string]any{"id": "relay", "test": []string{"m"}, "account": a})
	if lifted != nil {
		t.Fatalf("pinned to sk-a, refused: lifted %v", lifted)
	}
	// every key: sk-b's answer lifts sk-b's alone
	ask(map[string]any{"id": "relay", "test": []string{"m"}, "every": true})
	if !slices.Equal(lifted, []string{"relay#" + b, "relay#" + b + "/m"}) {
		t.Fatalf("every key: lifted %v", lifted)
	}
	// one key, which a result doesn't name: answered, its notice goes
	for _, id := range []string{"solo", "typed"} {
		if err := provider.Save(provider.Provider{ID: id, Name: id, Chat: up.URL + "/v1", Icon: "generic", Key: map[string]string{"solo": "sk-b", "typed": "sk-a"}[id], Models: []string{"m"}}); err != nil {
			t.Fatal(err)
		}
		noted[id] = true
	}
	lifted = nil
	ask(map[string]any{"id": "solo", "test": []string{"m"}})
	if !slices.Equal(lifted, []string{"solo"}) {
		t.Fatalf("one key: lifted %v", lifted)
	}
	// the editor's form with another value pasted over the saved sk-a:
	// sk-b's answer says nothing of sk-a's
	lifted = nil
	ask(map[string]any{"id": "typed", "test": []string{"m"}, "typed": true, "key": "sk-b", "chat": up.URL + "/v1"})
	if lifted != nil {
		t.Fatalf("typed key: lifted %v", lifted)
	}
}

func TestKeyRemovedOrAddedLiftsWhatWasKeptOfIt(t *testing.T) {
	sandboxHome(t)
	var lifted []string
	old := liftRests
	liftRests = func(keys []string) { lifted = append(lifted, keys...) }
	t.Cleanup(func() { liftRests = old })
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Chat: "http://127.0.0.1:1/v1", Key: "sk-a", KeyName: "Personal",
		Keys: []provider.KeyAccount{{Name: "Team", Key: "sk-b"}, {Name: "Third", Key: "sk-c"}}}); err != nil {
		t.Fatal(err)
	}
	b := provider.KeyID("sk-b")
	mux := http.NewServeMux()
	providerRoutes(mux, nil)
	post := func(action, body string) {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/keys/"+action, strings.NewReader(body)))
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", action, w.Code, w.Body)
		}
	}
	post("remove", `{"id":"relay","ref":"`+b+`"}`)
	if !slices.Equal(lifted, []string{"relay#" + b}) {
		t.Fatalf("removed: lifted %v", lifted)
	}
	// a key removed before this was let go comes back with nothing kept
	lifted = nil
	post("add", `{"id":"relay","name":"Team","key":"sk-b"}`)
	if !slices.Equal(lifted, []string{"relay#" + b}) {
		t.Fatalf("added again: lifted %v", lifted)
	}
	// a rename changes no key: nothing is lifted
	lifted = nil
	post("rename", `{"id":"relay","ref":"`+b+`","name":"Team 2"}`)
	if lifted != nil {
		t.Fatalf("renamed: lifted %v", lifted)
	}
}

// #10809: when a single-key provider rested on bare id, its old key was
// disabled (or the provider had no enabled keys), and a brand-new key is
// added as the sole enabled key, keysChanged must lift bare id too so the
// new key doesn't inherit the stale 429 rest/notice. Adding a second enabled
// key beside an already-enabled key still lifts only id#ref.
func TestKeysChangedLiftsBareProviderWhenAddedKeyIsSoleEnabled(t *testing.T) {
	t.Run("old key disabled then new key added", func(t *testing.T) {
		sandboxHome(t)
		var lifted []string
		old := liftRests
		liftRests = func(keys []string) { lifted = append(lifted, keys...) }
		t.Cleanup(func() { liftRests = old })
		if err := provider.Save(provider.Provider{
			ID: "relay", Name: "Relay", Chat: "http://127.0.0.1:1/v1",
			Keys: []provider.KeyAccount{{Name: "Old", Key: "sk-old", Off: true}},
		}); err != nil {
			t.Fatal(err)
		}
		before := keyRefs("relay")
		if err := provider.Save(provider.Provider{
			ID: "relay", Name: "Relay", Chat: "http://127.0.0.1:1/v1",
			Keys: []provider.KeyAccount{
				{Name: "Old", Key: "sk-old", Off: true},
				{Name: "Fresh", Key: "sk-fresh"},
			},
		}); err != nil {
			t.Fatal(err)
		}
		keysChanged("relay", before)
		fresh := provider.KeyID("sk-fresh")
		want := []string{"relay", "relay#" + fresh}
		if !slices.Equal(lifted, want) {
			t.Fatalf("lifted %v, want %v", lifted, want)
		}
	})

	t.Run("zero keys then first key added", func(t *testing.T) {
		sandboxHome(t)
		var lifted []string
		old := liftRests
		liftRests = func(keys []string) { lifted = append(lifted, keys...) }
		t.Cleanup(func() { liftRests = old })
		if err := provider.Save(provider.Provider{
			ID: "relay", Name: "Relay", Chat: "http://127.0.0.1:1/v1",
		}); err != nil {
			t.Fatal(err)
		}
		before := keyRefs("relay")
		if err := provider.Save(provider.Provider{
			ID: "relay", Name: "Relay", Chat: "http://127.0.0.1:1/v1",
			Key: "sk-first",
		}); err != nil {
			t.Fatal(err)
		}
		keysChanged("relay", before)
		first := provider.KeyID("sk-first")
		want := []string{"relay", "relay#" + first}
		if !slices.Equal(lifted, want) {
			t.Fatalf("lifted %v, want %v", lifted, want)
		}
	})

	t.Run("second enabled key added beside existing enabled key", func(t *testing.T) {
		sandboxHome(t)
		var lifted []string
		old := liftRests
		liftRests = func(keys []string) { lifted = append(lifted, keys...) }
		t.Cleanup(func() { liftRests = old })
		if err := provider.Save(provider.Provider{
			ID: "relay", Name: "Relay", Chat: "http://127.0.0.1:1/v1",
			Key: "sk-one",
		}); err != nil {
			t.Fatal(err)
		}
		before := keyRefs("relay")
		if err := provider.Save(provider.Provider{
			ID: "relay", Name: "Relay", Chat: "http://127.0.0.1:1/v1",
			Key: "sk-one", Keys: []provider.KeyAccount{{Name: "Two", Key: "sk-two"}},
		}); err != nil {
			t.Fatal(err)
		}
		keysChanged("relay", before)
		two := provider.KeyID("sk-two")
		want := []string{"relay#" + two}
		if !slices.Equal(lifted, want) {
			t.Fatalf("lifted %v, want %v", lifted, want)
		}
	})
}
