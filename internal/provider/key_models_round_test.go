package provider

import (
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// hadAllBut is KeysHeld of p before the keys of added were.
func hadAllBut(p Provider, added ...string) map[string]map[string]bool {
	had := map[string]bool{}
	for _, k := range p.KeysOn() {
		if !slices.Contains(added, k.Key) {
			had[keyID(k.Key)] = true
		}
	}
	return map[string]map[string]bool{p.ID: had}
}

// Keys added are given their own lists by the provider's one round
// (#9997's other half): each key asked once, the new ones before the
// hundred still unread, and never more than eight at once.
func TestNewKeysAreReadFirstInTheOneRound(t *testing.T) {
	prefillHome(t)
	p := manyKeys(103) // and the first: 104, thirteen eights
	if err := Save(p); err != nil {
		t.Fatal(err)
	}
	added := []string{"sk-key-0007", "sk-key-0050", "sk-key-0102"}
	asked := listsAnswered(t, func(int) (int, string) { return http.StatusOK, `{"data":[{"id":"all"}]}` })
	if _, err := p.FetchNewKeys(t.Context(), hadAllBut(p, added...)); err != nil {
		t.Fatal(err)
	}
	got := asked()
	for _, k := range added {
		if !slices.Contains(got[:keyReadsAtOnce], k) {
			t.Errorf("%s, just added, was asked after the first eight", k)
		}
	}
	slices.Sort(got)
	if n := len(slices.Compact(slices.Clone(got))); len(got) != 104 || n != 104 {
		t.Errorf("%d requests for the lists of %d keys, want each of 104 asked once", len(got), n)
	}
	if n := heldAtOnce(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":[{"id":"all"}]}`))
	}, func() { _, _ = p.FetchNewKeys(t.Context(), hadAllBut(p, added...)) }); n != keyReadsAtOnce {
		t.Errorf("%d keys asked at once, want %d", n, keyReadsAtOnce)
	}
}

// A 429 ends the round for the keys added too: those read have their own
// lists, those that weren't stay on every model, and the next fetch asks
// them first and gives them theirs.
func TestNewKeysRoundStopsAtTooManyRequests(t *testing.T) {
	prefillHome(t)
	p := manyKeys(39)
	if err := Save(p); err != nil {
		t.Fatal(err)
	}
	limited := true
	asked := listsAnswered(t, func(n int) (int, string) {
		switch {
		case limited && n == 3:
			return http.StatusTooManyRequests, tooMany
		case n == 1:
			return http.StatusOK, `{"data":[{"id":"a"},{"id":"b"}]}`
		}
		return http.StatusOK, `{"data":[{"id":"a"}]}`
	})
	if _, err := p.FetchNewKeys(t.Context(), hadAllBut(p, func() (all []string) {
		for _, k := range p.KeysOn() {
			all = append(all, k.Key)
		}
		return
	}()...)); err != nil {
		t.Fatal(err)
	}
	got := asked()
	if len(got) != keyReadsAtOnce {
		t.Fatalf("%d keys asked with one told too many requests, want %d", len(got), keyReadsAtOnce)
	}
	given := func() (keys []string) {
		q, err := Find(p.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, k := range q.KeysOn() {
			if ms := q.AccountModels[accountKey(keyID(k.Key))]; ms != nil {
				if !slices.Equal(ms, []string{"a"}) {
					t.Errorf("%s was given %v, want its own list", k.Key, ms)
				}
				keys = append(keys, k.Key)
			}
		}
		return
	}
	// the first one asked serves all there is, one was turned away
	if g := given(); len(g) != keyReadsAtOnce-2 || slices.ContainsFunc(g, func(k string) bool { return !slices.Contains(got, k) }) {
		t.Errorf("given a list: %v, want six of the asked %v", g, got)
	}
	limited = false
	if _, err := p.Fetch(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, k := range asked()[:32] {
		if slices.Contains(got, k) {
			t.Errorf("%s, asked before, went ahead of a key never asked", k)
		}
	}
	if g := given(); len(g) != 39 {
		t.Errorf("%d keys have their own list with every key read, want all but the one with every model", len(g))
	}
}

// The list a key added is given is its own as answered, an embedding model
// with it, whichever way it was read.
func TestNewKeysRoundKeepsEmbeddingModels(t *testing.T) {
	prefillHome(t)
	srv := keyRelay(t, map[string]string{
		"sk-all": groupAll,
		"sk-new": `{"data":[{"id":"gpt-5.5"},{"id":"text-embedding-3-large"}]}`,
	})
	p := Provider{ID: "relay", Name: "Relay", Chat: srv.URL + "/v1", Key: "sk-all", Keys: []KeyAccount{{Key: "sk-new"}}}
	if err := Save(p); err != nil {
		t.Fatal(err)
	}
	if _, err := p.FetchNewKeys(t.Context(), hadAllBut(p, "sk-new")); err != nil {
		t.Fatal(err)
	}
	q, err := Find("relay")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := q.AccountModels[keyID("sk-new")], []string{"gpt-5.5", "text-embedding-3-large"}; !slices.Equal(got, want) {
		t.Errorf("the key added has %v, want %v", got, want)
	}
}

// What the user set for a key while its list was read stays: every model,
// a list of theirs, or the key removed.
func TestNewKeysRoundLeavesWhatTheUserSet(t *testing.T) {
	prefillHome(t)
	p := manyKeys(4)
	if err := Save(p); err != nil {
		t.Fatal(err)
	}
	id := func(n int) string { return keyID(p.Keys[n].Key) }
	q := p
	q.Keys = slices.Clone(p.Keys[:3])
	q.AccountModelsAll = map[string]bool{id(0): true}
	q.AccountModels = map[string][]string{id(1): {"mine"}}
	if err := Save(q); err != nil {
		t.Fatal(err)
	}
	if n := p.giveOwnLists(map[string][]string{id(0): {"a"}, id(1): {"a"}, id(2): {"a"}, id(3): {"a"}, keyID("sk-first"): {"a", "b"}}); n != 1 {
		t.Errorf("%d keys given a list, want the one left to magpie", n)
	}
	got, err := Find("relay")
	if err != nil {
		t.Fatal(err)
	}
	if am := got.AccountModels; len(am) != 2 || !slices.Equal(am[id(1)], []string{"mine"}) || !slices.Equal(am[id(2)], []string{"a"}) || !got.AccountModelsAll[id(0)] {
		t.Errorf("models %v, all %v", am, got.AccountModelsAll)
	}
}

// Keys read with no list of the provider's fetched (an import from other
// apps) are one round over all the providers: eight at once in all, a host
// that answers 429 is left alone while the other's keys are read, and a
// key the gateway holds isn't asked.
func TestPrefillNewKeysIsOneRound(t *testing.T) {
	prefillHome(t)
	a, b := manyKeys(19), manyKeys(19)
	b.ID, b.Name, b.Chat = "other", "Other", "https://other.example/v1"
	for _, p := range []Provider{a, b} {
		if err := Save(p); err != nil {
			t.Fatal(err)
		}
	}
	none := map[string]map[string]bool{}
	if n := heldAtOnce(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":[{"id":"all"}]}`))
	}, func() { PrefillNewKeys(t.Context(), none) }); n != keyReadsAtOnce {
		t.Errorf("%d keys asked at once, want %d", n, keyReadsAtOnce)
	}

	was := KeyHeld
	t.Cleanup(func() { KeyHeld = was })
	KeyHeld = func(p Provider, k KeyAccount, _ time.Time) bool { return p.ID == "other" && k.Key == "sk-key-0003" }
	var mu sync.Mutex
	asked := map[string][]string{} // by host
	old := http.DefaultClient.Transport
	t.Cleanup(func() { http.DefaultClient.Transport = old })
	http.DefaultClient.Transport = cmdBalanceTransport(func(r *http.Request) (*http.Response, error) {
		mu.Lock()
		asked[r.URL.Host] = append(asked[r.URL.Host], bearer(r))
		mu.Unlock()
		code, body := http.StatusOK, `{"data":[{"id":"all"}]}`
		if r.URL.Host == "relay.example" {
			code, body = http.StatusTooManyRequests, tooMany
		}
		return &http.Response{StatusCode: code, Header: http.Header{"Content-Type": {"application/json"}},
			Body: listBody{strings.NewReader(body), func() {}}, Request: r}, nil
	})
	PrefillNewKeys(t.Context(), none)
	// each of the eight asking is told once at most
	if n := len(asked["relay.example"]); n > keyReadsAtOnce {
		t.Errorf("%d keys asked of a host that answers 429, want %d at most", n, keyReadsAtOnce)
	}
	if got := asked["other.example"]; len(got) != 19 || slices.Contains(got, "sk-key-0003") {
		t.Errorf("%d keys asked of the other host (%v), want its 20 but the one held", len(got), got)
	}
}
