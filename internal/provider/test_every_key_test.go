package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// everyKeyRelay is a vendor that answers a key the models serves names,
// turns away a key it doesn't know (401) and one it knows for a model it
// doesn't serve that key (503, new-api's "no available channel"), and
// counts the requests it has out at once, in all and by key.
type everyKeyRelay struct {
	mu            sync.Mutex
	asked         []string
	out, most     int
	outBy, mostBy map[string]int
	serves        map[string][]string
	hold          time.Duration
}

func (v *everyKeyRelay) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var in struct{ Model string }
	_ = json.NewDecoder(r.Body).Decode(&in)
	key := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	v.mu.Lock()
	v.asked = append(v.asked, key+":"+in.Model)
	v.out++
	v.outBy[key]++
	v.most, v.mostBy[key] = max(v.most, v.out), max(v.mostBy[key], v.outBy[key])
	models, known := v.serves[key]
	v.mu.Unlock()
	time.Sleep(v.hold)
	v.mu.Lock()
	v.out--
	v.outBy[key]--
	v.mu.Unlock()
	switch {
	case !known:
		w.WriteHeader(http.StatusUnauthorized)
		fmt.Fprint(w, `{"error":{"message":"Invalid token","type":"new_api_error"}}`)
	case !strings.Contains(" "+strings.Join(models, " ")+" ", " "+in.Model+" "):
		w.WriteHeader(http.StatusServiceUnavailable)
		fmt.Fprintf(w, `{"error":{"message":"no available channel for model %s under group default","type":"new_api_error"}}`, in.Model)
	default:
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"choices":[{"message":{"content":"hi"}}]}`)
	}
}

func (v *everyKeyRelay) askedOf(key string) []string {
	v.mu.Lock()
	defer v.mu.Unlock()
	var out []string
	for _, a := range v.asked {
		if strings.HasPrefix(a, key+":") {
			out = append(out, strings.TrimPrefix(a, key+":"))
		}
	}
	return out
}

// RainsFlyToDead on X: Test models asked each model with the first key
// that serves it, so a dead key, or one the vendor serves some models on
// and not others, never showed. TestEveryKey asks each model on every key
// that's on, and says by key what each answered: sk-a serves both, sk-b
// only m1, sk-dead is refused, and sk-off, turned off, isn't asked.
func TestEveryKeyIsAskedEachModel(t *testing.T) {
	probeHome(t)
	v := &everyKeyRelay{outBy: map[string]int{}, mostBy: map[string]int{},
		serves: map[string][]string{"sk-a": {"m1", "m2"}, "sk-b": {"m1"}, "sk-off": {"m1", "m2"}}}
	srv := httptest.NewServer(v)
	t.Cleanup(srv.Close)
	p := Provider{ID: "relay", Name: "Relay", Chat: srv.URL + "/v1", Key: "sk-a", KeyName: "first",
		Keys:   []KeyAccount{{Name: "second", Key: "sk-b"}, {Key: "sk-dead"}, {Name: "off", Key: "sk-off", Off: true}},
		Models: []string{"m1", "m2", "m3"}}
	ks := p.TestEveryKey(context.Background(), []string{"m1", "m2", "m3"})
	if len(ks) != 3 {
		t.Fatalf("keys on: %+v", ks)
	}
	want := []struct {
		id, name string
		ok       []bool
		status   int
	}{
		{keyID("sk-a"), "first", []bool{true, true, false}, 0},
		{keyID("sk-b"), "second", []bool{true, false, false}, 0},
		{keyID("sk-dead"), Mask("sk-dead"), []bool{false, false, false}, http.StatusUnauthorized},
	}
	for i, w := range want {
		k := ks[i]
		if k.ID != w.id || k.Name != w.name || len(k.Results) != 3 {
			t.Fatalf("key %d: %+v, want %s %s", i, k, w.id, w.name)
		}
		for j, r := range k.Results {
			if r.Model != []string{"m1", "m2", "m3"}[j] || r.OK != w.ok[j] || w.status != 0 && r.Status != w.status {
				t.Errorf("%s on %s: %+v", w.name, r.Model, r)
			}
		}
	}
	// a key refused on its first model isn't asked the others
	if got := v.askedOf("sk-dead"); len(got) != 1 || got[0] != "m1" {
		t.Errorf("the dead key was asked %v", got)
	}
	if got := v.askedOf("sk-off"); len(got) != 0 {
		t.Errorf("a key turned off was asked %v", got)
	}
	if got := v.askedOf("sk-b"); len(got) != 3 {
		t.Errorf("sk-b was asked %v, want each model once", got)
	}
}

// Many keys don't flood the vendor: at most everyKeyAtOnce requests are
// out at once, and four of one key, however many keys and models.
func TestEveryKeyIsBounded(t *testing.T) {
	probeHome(t)
	v := &everyKeyRelay{outBy: map[string]int{}, mostBy: map[string]int{}, serves: map[string][]string{}, hold: 20 * time.Millisecond}
	models := []string{"m1", "m2", "m3", "m4", "m5", "m6", "m7"}
	p := Provider{ID: "relay", Name: "Relay", Models: models}
	for i := range 12 {
		k := fmt.Sprintf("sk-%02d", i)
		v.serves[k] = models
		if i == 0 {
			p.Key = k
		} else {
			p.Keys = append(p.Keys, KeyAccount{Key: k})
		}
	}
	srv := httptest.NewServer(v)
	t.Cleanup(srv.Close)
	p.Chat = srv.URL + "/v1"
	ks := p.TestEveryKey(context.Background(), models)
	for _, k := range ks {
		for _, r := range k.Results {
			if !r.OK {
				t.Fatalf("%s on %s: %+v", k.Name, r.Model, r)
			}
		}
	}
	if len(ks) != 12 || len(v.asked) != 12*len(models) {
		t.Fatalf("%d keys, %d asked", len(ks), len(v.asked))
	}
	if v.most > everyKeyAtOnce {
		t.Errorf("%d requests out at once, over %d", v.most, everyKeyAtOnce)
	}
	for k, n := range v.mostBy {
		if n > 4 {
			t.Errorf("%s had %d requests out at once, over 4", k, n)
		}
	}
}

// One key on, or a signed-in provider, is TestModels' to test: nothing
// by key comes back.
func TestEveryKeyNeedsSeveral(t *testing.T) {
	probeHome(t)
	one := Provider{ID: "relay", Chat: "http://127.0.0.1:1/v1", Key: "sk-a", Keys: []KeyAccount{{Key: "sk-b", Off: true}}}
	if ks := one.TestEveryKey(context.Background(), []string{"m"}); ks != nil {
		t.Fatalf("one key on: %+v", ks)
	}
	signed := Provider{ID: "codex", Account: &Account{Agent: "codex", User: "a@example.com"}, Key: "sk-a", Keys: []KeyAccount{{Key: "sk-b"}}}
	if ks := signed.TestEveryKey(context.Background(), []string{"m"}); ks != nil {
		t.Fatalf("signed in: %+v", ks)
	}
}
