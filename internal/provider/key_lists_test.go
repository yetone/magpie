package provider

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
)

func bearer(r *http.Request) string {
	return strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
}

// keysListing are the ids of the keys p's list says have model.
func keysListing(p Provider, model string) []string {
	ms, _, _ := catalog.Live(p.ID)
	for _, m := range ms {
		if m.ID == model {
			return m.Keys
		}
	}
	return nil
}

// #9997 (haha2009, 487 keys at NVIDIA): a provider's keys were asked for
// their lists one after another, 1.4 seconds each. They are asked eight at
// a time, and the list is the one it was: the models in the order the keys
// list them, each with its keys in the keys' order.
func TestKeyListsEightAtOnce(t *testing.T) {
	prefillHome(t)
	p := manyKeys(30)
	p.Chat = "http://relay.example/v1"
	if err := Save(p); err != nil {
		t.Fatal(err)
	}
	var ms []catalog.Model
	var err error
	most := heldAtOnce(t, func(w http.ResponseWriter, r *http.Request) {
		// the first key lists its own model after the one they all have
		if k := bearer(r); k != "sk-key-0029" {
			fmt.Fprintf(w, `{"data":[{"id":"all"},{"id":"of-%s"}]}`, k)
			return
		}
		io.WriteString(w, `{"data":[{"id":"last"},{"id":"all"}]}`)
	}, func() { ms, err = p.Fetch(t.Context()) })
	if err != nil {
		t.Fatal(err)
	}
	if most != keyReadsAtOnce {
		t.Errorf("%d keys asked for their list at once, want %d", most, keyReadsAtOnce)
	}
	var ids, want, keys []string
	for _, m := range ms {
		ids = append(ids, m.ID)
	}
	want = append(want, "all")
	for _, k := range p.KeysOn() {
		if keys = append(keys, keyID(k.Key)); k.Key != "sk-key-0029" {
			want = append(want, "of-"+k.Key)
		}
	}
	if want = append(want, "last"); !slices.Equal(ids, want) {
		t.Errorf("lists %v\nwant  %v", ids, want)
	}
	if got := keysListing(p, "all"); !slices.Equal(got, keys) {
		t.Errorf("the keys that have it are %v\nwant %v", got, keys)
	}
}

// Some keys refused: the list is read with the others, and how many
// weren't, of how many and why is told, by a fetch and by the refresh; a
// key not read keeps the models it had. None read, the fetch fails, and
// the list stays as it was: it was a list fetched just now.
func TestKeyListsPartlyRead(t *testing.T) {
	prefillHome(t)
	var mu sync.Mutex
	refused := map[string]bool{}
	refuse := func(keys ...string) {
		mu.Lock()
		defer mu.Unlock()
		clear(refused)
		for _, k := range keys {
			refused[k] = true
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		no := refused[bearer(r)]
		mu.Unlock()
		if no {
			http.Error(w, `{"error":{"message":"too many requests"}}`, http.StatusTooManyRequests)
			return
		}
		fmt.Fprintf(w, `{"data":[{"id":"all"},{"id":"of-%s"}]}`, bearer(r))
	}))
	t.Cleanup(srv.Close)
	p := Provider{ID: "relay", Name: "Relay", Chat: srv.URL + "/v1", Key: "a", Keys: []KeyAccount{{Key: "b"}, {Key: "c"}}}
	if err := Save(p); err != nil {
		t.Fatal(err)
	}
	every := []string{keyID("a"), keyID("b"), keyID("c")}
	fetch := func() (KeysRead, error) {
		ctx, n := CountKeysRead(t.Context())
		_, err := p.Fetch(ctx)
		return *n, err
	}
	if n, err := fetch(); err != nil || n != (KeysRead{Keys: 3}) {
		t.Fatalf("every key read: %+v, %v", n, err)
	}

	refuse("a", "c")
	n, err := fetch()
	if err != nil || n.Keys != 3 || n.Unread != 2 || n.Err == nil || !strings.Contains(n.Err.Error(), "too many requests") {
		t.Errorf("two of three refused: %+v, %v", n, err)
	}
	if got := keysListing(p, "all"); !slices.Equal(got, every) || !slices.Equal(keysListing(p, "of-a"), every[:1]) {
		t.Errorf("the keys not read lost what they had: all of %v, of-a of %v", got, keysListing(p, "of-a"))
	}
	ls := RefreshLists(t.Context())
	if len(ls) != 1 || ls[0].Unread != 2 || ls[0].Keys != 3 || ls[0].Models != 4 || ls[0].Change == nil || ls[0].Err == nil {
		t.Errorf("the refresh told %+v, want 2 of 3 keys not read, 4 models and how the list changed", ls)
	}

	refuse("a", "b", "c")
	before, _ := p.Fetched()
	n, err = fetch()
	if err == nil || !strings.Contains(err.Error(), "too many requests") || n.Unread != 3 {
		t.Errorf("every key refused: %+v, %v, want why", n, err)
	}
	if after, _ := p.Fetched(); !after.Equal(before) || len(keysListing(p, "all")) != 3 {
		t.Errorf("no key read, and the list is of %v with %v, want the one of %v", after, keysListing(p, "all"), before)
	}
	if ls := RefreshLists(t.Context()); len(ls) != 1 || ls[0].Err == nil || ls[0].Unread != 0 {
		t.Errorf("the refresh told %+v, want a list not read", ls)
	}
}

// More keys than there is time for: each fetch goes on with the keys no
// fetch has read, so a few of them read every key. They were asked in the
// list's order each time, and the last ones never were (#9997).
func TestKeyListsGoOnWithTheUnread(t *testing.T) {
	prefillHome(t)
	const answered = 2 * keyReadsAtOnce // each fetch, before the time is over
	var mu sync.Mutex
	var n int
	var over context.CancelFunc
	batch := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		n++
		i, end, in := n, over, batch
		if n%keyReadsAtOnce == 0 {
			// answered once all asked together are here: one taken up
			// later never comes in before one of these
			batch = make(chan struct{})
			close(in)
		}
		mu.Unlock()
		if i > answered {
			if i == answered+keyReadsAtOnce {
				end()
			}
			<-r.Context().Done()
			return
		}
		select {
		case <-in:
		case <-r.Context().Done():
			return
		}
		io.WriteString(w, `{"data":[{"id":"all"}]}`)
	}))
	t.Cleanup(srv.Close)
	p := manyKeys(39)
	p.Chat = srv.URL + "/v1"
	if err := Save(p); err != nil {
		t.Fatal(err)
	}
	for i, want := range []int{16, 32, 40} {
		ctx, cancel := context.WithCancel(t.Context())
		ctx, read := CountKeysRead(ctx)
		mu.Lock()
		n, over = 0, cancel
		mu.Unlock()
		if _, err := p.Fetch(ctx); err != nil {
			t.Fatal(err)
		}
		cancel()
		if read.Keys != 40 || read.Unread != 40-answered || read.Err == nil || read.Err == errNoTurn {
			t.Errorf("fetch %d: %+v, want %d of 40 not read, and why the first of them wasn't", i+1, *read, 40-answered)
		}
		if got := len(keysListing(p, "all")); got != want {
			t.Errorf("after %d fetches %d keys of 40 have a list, want %d", i+1, got, want)
		}
	}
}

// A provider whose keys take all the time there is to list their models is
// still asked its question: `magpie provider test` said "no answer in 0s"
// (#9997).
func TestTestAsksWithManyKeys(t *testing.T) {
	prefillHome(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			<-r.Context().Done()
			return
		}
		io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"hi\"}}]}\n\ndata: [DONE]\n\n")
	}))
	t.Cleanup(srv.Close)
	p := manyKeys(20)
	p.Chat, p.Models = srv.URL+"/v1", []string{"m"}
	if err := Save(p); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	if rs := p.Test(ctx); len(rs) != 1 || !rs[0].OK {
		t.Errorf("the test said %+v, want an answer", rs)
	}
}
