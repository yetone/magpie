package provider

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
)

// refreshVendor saves provider id, whose fake vendor answers its list with
// answer, as the i-th request it gets.
func refreshVendor(t *testing.T, id string, answer func(i int32, w http.ResponseWriter, r *http.Request)) *atomic.Int32 {
	t.Helper()
	var asked atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { answer(asked.Add(1), w, r) }))
	t.Cleanup(srv.Close)
	if err := Save(Provider{ID: id, Name: strings.ToUpper(id), Chat: srv.URL + "/v1", Key: "sk-" + id}); err != nil {
		t.Fatal(err)
	}
	return &asked
}

func listsOne(w http.ResponseWriter, id string) { fmt.Fprintf(w, `{"data":[{"id":%q}]}`, id) }

// The refresh asks refreshAtOnce providers at once, no fewer and no more,
// and tells each in the order of the list.
func TestRefreshListsAsksAFewAtOnce(t *testing.T) {
	prefillHome(t)
	var here, most atomic.Int32
	full := make(chan struct{})
	var once sync.Once
	var want []string
	for i := range 2*refreshAtOnce + 1 {
		id := fmt.Sprintf("p%d", i)
		want = append(want, id)
		refreshVendor(t, id, func(_ int32, w http.ResponseWriter, r *http.Request) {
			n := here.Add(1)
			defer here.Add(-1)
			for m := most.Load(); n > m && !most.CompareAndSwap(m, n); m = most.Load() {
			}
			if n == refreshAtOnce {
				// one more, asked beside them, would come now
				time.AfterFunc(200*time.Millisecond, func() { once.Do(func() { close(full) }) })
			}
			select {
			case <-full:
			case <-r.Context().Done():
				return
			}
			listsOne(w, id)
		})
	}
	var got []string
	for _, l := range RefreshLists(t.Context()) {
		if l.Err != nil || l.Models != 1 || l.Name != strings.ToUpper(l.ID) {
			t.Errorf("%+v, want its one model", l)
		}
		got = append(got, l.ID)
	}
	if !slices.Equal(got, want) {
		t.Errorf("told %v, want %v", got, want)
	}
	if n := most.Load(); n != refreshAtOnce {
		t.Errorf("%d asked at once, want %d", n, refreshAtOnce)
	}
}

// Providers at one host are asked one after another, and one that waits
// for its host doesn't hold those after it.
func TestRefreshListsNeverTwoAtOneHost(t *testing.T) {
	prefillHome(t)
	var here, together atomic.Int32
	var past atomic.Bool
	other := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if here.Add(1) > 1 {
			together.Add(1)
		}
		defer here.Add(-1)
		if !past.Swap(true) { // the first of them, till z is asked beside it
			select {
			case <-other:
			case <-r.Context().Done():
				return
			}
		}
		time.Sleep(20 * time.Millisecond)
		listsOne(w, "m")
	}))
	t.Cleanup(srv.Close)
	for _, id := range []string{"a", "b", "c"} {
		if err := Save(Provider{ID: id, Name: id, Chat: srv.URL + "/" + id + "/v1", Key: "sk-" + id}); err != nil {
			t.Fatal(err)
		}
	}
	refreshVendor(t, "z", func(i int32, w http.ResponseWriter, r *http.Request) {
		if i == 1 {
			close(other)
		}
		listsOne(w, "m")
	})
	for _, l := range RefreshLists(t.Context()) {
		if l.Err != nil {
			t.Errorf("%s: %v", l.ID, l.Err)
		}
	}
	if n := together.Load(); n > 0 {
		t.Errorf("%d requests came while another was at that host", n)
	}
}

// What a fetch may ask: a provider's endpoints, one per host, with the
// port its scheme has anyway left out.
func TestListHosts(t *testing.T) {
	prefillHome(t)
	p := Provider{ID: "x", Name: "X", Chat: "https://API.example.com:443/v1", Anthropic: "https://api.example.com/anthropic", ModelsURL: "https://list.example.com/models", Key: "k"}
	if got, want := p.listHosts(), []string{"api.example.com", "list.example.com"}; !slices.Equal(got, want) {
		t.Errorf("listHosts = %v, want %v", got, want)
	}
}

// With the time over, each provider whose turn didn't come is told as not
// asked, and was asked nothing; each that didn't answer says so. All keep
// the list they had.
func TestRefreshListsTellsWhoWasNotAsked(t *testing.T) {
	prefillHome(t)
	var asked []*atomic.Int32
	var stuck atomic.Bool
	for i := range 3 * refreshAtOnce {
		asked = append(asked, refreshVendor(t, fmt.Sprintf("p%02d", i), func(_ int32, w http.ResponseWriter, r *http.Request) {
			if stuck.Load() {
				<-r.Context().Done()
				return
			}
			listsOne(w, "had")
		}))
	}
	for _, l := range RefreshLists(t.Context()) {
		if l.Err != nil {
			t.Fatalf("%+v", l)
		}
	}
	stuck.Store(true)
	for _, n := range asked {
		n.Store(0)
	}
	t.Cleanup(RefreshTimesForTest(refreshFor, catalogFirst, 600*time.Millisecond))
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	ls := RefreshLists(ctx)
	if len(ls) != len(asked) {
		t.Fatalf("%d told of %d: %+v", len(ls), len(asked), ls)
	}
	for i, l := range ls {
		n := asked[i].Load()
		switch {
		case errors.Is(l.Err, errNoTurn):
			if n > 0 {
				t.Errorf("%s was asked %d times, told as not asked", l.ID, n)
			}
		case l.Err == nil || !strings.HasPrefix(l.Err.Error(), "no answer in "):
			t.Errorf("%s: %v, want no answer", l.ID, l.Err)
		}
		if i >= 2*refreshAtOnce && !errors.Is(l.Err, errNoTurn) {
			t.Errorf("%s: %v, want not asked", l.ID, l.Err)
		}
		if ms, _, _ := catalog.Live(l.ID); len(ms) != 1 || ms[0].ID != "had" {
			t.Errorf("%s lists %v, want the list it had", l.ID, ms)
		}
	}
}

// Lists that come at once each take their gone pick out of providers.json,
// and none undoes another's.
func TestRefreshListsKeepsEveryonesPicks(t *testing.T) {
	prefillHome(t)
	var gone atomic.Bool
	ids := make([]string, refreshAtOnce)
	come := make([]sync.WaitGroup, 12) // each round's requests, together
	var round atomic.Int32
	for i := range ids {
		ids[i] = fmt.Sprintf("p%d", i)
		refreshVendor(t, ids[i], func(_ int32, w http.ResponseWriter, r *http.Request) {
			r0 := round.Load()
			come[r0].Done()
			come[r0].Wait()
			if gone.Load() {
				listsOne(w, "stays")
				return
			}
			fmt.Fprint(w, `{"data":[{"id":"stays"},{"id":"goes"}]}`)
		})
		p, err := Find(ids[i])
		if err != nil {
			t.Fatal(err)
		}
		p.Models = []string{"stays", "goes"}
		if err := Save(*p); err != nil {
			t.Fatal(err)
		}
	}
	for n := range come {
		round.Store(int32(n))
		gone.Store(n%2 == 1)
		come[n].Add(len(ids))
		for _, l := range RefreshLists(t.Context()) {
			if l.Err != nil {
				t.Fatalf("round %d: %+v", n, l)
			}
		}
		want := []string{"stays", "goes"}
		if gone.Load() {
			want = want[:1]
		}
		for _, id := range ids {
			p, err := Find(id)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(p.Models, want) {
				t.Errorf("round %d: %s's picks are %v, want %v", n, id, p.Models, want)
			}
		}
	}
}
