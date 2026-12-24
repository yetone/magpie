package provider

import (
	"context"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// listBody is a reply's body that says when it is let go: whoever asked
// has made its error of it then.
type listBody struct {
	io.Reader
	closed func()
}

func (b listBody) Close() error { b.closed(); return nil }

// listsAnswered has every request for a list answered by answer, the nth
// since asked was last called, with a status and a body. The requests are
// let in keyReadsAtOnce at a time and, when one of those is answered 429,
// the others are answered once that is read. asked gives their keys.
func listsAnswered(t *testing.T, answer func(n int) (int, string)) (asked func() []string) {
	t.Helper()
	type batch struct {
		in      int
		limited bool
		full    chan struct{}
		read    chan struct{} // the 429
	}
	next := func() *batch { return &batch{full: make(chan struct{}), read: make(chan struct{})} }
	var mu sync.Mutex
	var keys []string
	now := next()
	old := http.DefaultClient.Transport
	t.Cleanup(func() { http.DefaultClient.Transport = old })
	http.DefaultClient.Transport = cmdBalanceTransport(func(r *http.Request) (*http.Response, error) {
		mu.Lock()
		keys = append(keys, bearer(r))
		code, body := answer(len(keys))
		b, closed := now, func() {}
		if code == http.StatusTooManyRequests { // one a batch
			b.limited, closed = true, sync.OnceFunc(func() { close(b.read) })
		}
		if b.in++; b.in == keyReadsAtOnce {
			now = next()
			close(b.full)
		}
		mu.Unlock()
		select {
		case <-b.full:
		case <-time.After(20 * time.Second):
			t.Error("fewer keys asked at once than there are turns")
		}
		if b.limited && code != http.StatusTooManyRequests {
			<-b.read
		}
		return &http.Response{StatusCode: code, Header: http.Header{"Content-Type": {"application/json"}},
			Body: listBody{strings.NewReader(body), closed}, Request: r}, nil
	})
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		out := keys
		keys = nil
		return out
	}
}

const tooMany = `{"error":{"message":"slow down"}}`

// A key's 429 ends the round for the others at that host: none is asked
// beyond the ones asked with it, they count as not read, and the next
// fetch asks them first, the ones read before with those that never were,
// and the key turned away last.
func TestKeyListsStopAtTooManyRequests(t *testing.T) {
	prefillHome(t)
	p := manyKeys(39)
	p.Chat = "https://relay.example/v1"
	if err := Save(p); err != nil {
		t.Fatal(err)
	}
	var bad int // which request of the round is answered 429
	asked := listsAnswered(t, func(n int) (int, string) {
		if n == bad {
			return http.StatusTooManyRequests, tooMany
		}
		return http.StatusOK, `{"data":[{"id":"all"}]}`
	})
	var every []string
	for _, k := range p.KeysOn() {
		every = append(every, k.Key)
	}
	left := every // what the round before didn't ask
	for i, c := range []struct{ bad, asked, listed int }{
		{3, 8, 7},    // in the first eight
		{12, 16, 22}, // in the second: 7 and 15 read
		{0, 40, 40},  // none: every key is read
		{1, 8, 40},   // the lists read before stay
		{0, 40, 40},
	} {
		bad = c.bad
		ctx, read := CountKeysRead(t.Context())
		if _, err := p.Fetch(ctx); err != nil {
			t.Fatal(err)
		}
		got := asked()
		if len(got) != c.asked {
			t.Fatalf("round %d: %d keys asked, want %d", i+1, len(got), c.asked)
		}
		unread := 40 - c.asked
		if bad > 0 {
			unread++
			if read.Err == nil || !strings.Contains(read.Err.Error(), "slow down") {
				t.Errorf("round %d: the reason is %v, want the vendor's", i+1, read.Err)
			}
		}
		if read.Keys != 40 || read.Unread != unread {
			t.Errorf("round %d: %+v, want %d of 40 not read", i+1, *read, unread)
		}
		if n := len(keysListing(p, "all")); n != c.listed {
			t.Errorf("round %d: %d keys have a list, want %d", i+1, n, c.listed)
		}
		for _, k := range got[:min(len(got), len(left))] {
			if !slices.Contains(left, k) {
				t.Errorf("round %d: %s, asked in the last round, went before one it left out", i+1, k)
			}
		}
		left = nil
		for _, k := range every {
			if !slices.Contains(got, k) {
				left = append(left, k)
			}
		}
	}
}

// A 429 is one host's: the keys at another are all asked. And it counts
// though another of the key's bases gave its list, which hides it from
// the fetch's error.
func TestKeyListsStopAtOneHost(t *testing.T) {
	prefillHome(t)
	p := Provider{ID: "relay", Name: "Relay", Chat: "https://busy.example/v1", Anthropic: "https://free.example", Key: "chat-0", KeyProtocol: Chat}
	for _, k := range []string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11", "12", "13", "14", "15", "16", "17", "18", "19"} {
		p.Keys = append(p.Keys, KeyAccount{Key: "chat-" + k, Protocol: Chat})
	}
	for _, k := range []string{"0", "1", "2", "3", "4", "5", "6"} {
		p.Keys = append(p.Keys, KeyAccount{Key: "claude-" + k, Protocol: Anthropic})
	}
	if err := Save(p); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	asked := map[string]int{}
	seen := make(chan struct{})
	refused := sync.OnceFunc(func() { close(seen) })
	old := http.DefaultClient.Transport
	t.Cleanup(func() { http.DefaultClient.Transport = old })
	http.DefaultClient.Transport = cmdBalanceTransport(func(r *http.Request) (*http.Response, error) {
		mu.Lock()
		asked[r.URL.Host]++
		mu.Unlock()
		res := &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}}, Request: r,
			Body: io.NopCloser(strings.NewReader(`{"data":[{"id":"all"}]}`))}
		if r.URL.Host == "busy.example" {
			res.StatusCode = http.StatusTooManyRequests
			res.Body = listBody{strings.NewReader(tooMany), refused}
			return res, nil
		}
		select {
		case <-seen: // the busy host's first answer is read
		case <-r.Context().Done():
		}
		return res, nil
	})
	// seven keys at the free host: one of the first eight is the busy one's
	ctx, read := CountKeysRead(t.Context())
	if _, err := p.Fetch(ctx); err != nil {
		t.Fatal(err)
	}
	if asked["free.example"] != 7 || asked["busy.example"] > 8 || read.Unread != 20 {
		t.Errorf("asked %v, %+v, want 7 at the free host, at most 8 at the busy one, 20 not read", asked, *read)
	}

	// each key at both: the free one's list is the key's
	both := Provider{ID: "both", Name: "Both", Chat: p.Chat, Anthropic: p.Anthropic, Key: "k-0"}
	for _, k := range []string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11"} {
		both.Keys = append(both.Keys, KeyAccount{Key: "k-" + k})
	}
	if err := Save(both); err != nil {
		t.Fatal(err)
	}
	ctx, read = CountKeysRead(t.Context())
	if _, err := both.Fetch(ctx); err != nil {
		t.Fatal(err)
	}
	if n := len(keysListing(both, "all")); n != 8 || read.Unread != 4 || !errors.Is(read.Err, errKeyLimited) {
		t.Errorf("%d keys read, %+v, want 8 and the other 4 not asked", n, *read)
	}
}

// A key resting or at its cap isn't asked for its list, never read or not:
// it counts as not read and keeps what it had. With every key held, the
// ones read before are asked, as a provider's only key is.
func TestKeyListsLeaveHeldKeysAlone(t *testing.T) {
	prefillHome(t)
	var mu sync.Mutex
	var asked []string
	old, oldHeld := http.DefaultClient.Transport, KeyHeld
	t.Cleanup(func() { http.DefaultClient.Transport, KeyHeld = old, oldHeld })
	http.DefaultClient.Transport = cmdBalanceTransport(func(r *http.Request) (*http.Response, error) {
		mu.Lock()
		asked = append(asked, bearer(r))
		mu.Unlock()
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}}, Request: r,
			Body: io.NopCloser(strings.NewReader(`{"data":[{"id":"all"}]}`))}, nil
	})
	held := map[string]bool{}
	KeyHeld = func(q Provider, k KeyAccount, now time.Time) bool { return q.ID == "relay" && held[k.Key] }
	p := Provider{ID: "relay", Name: "Relay", Chat: "https://relay.example/v1", Key: "a", Keys: []KeyAccount{{Key: "b"}, {Key: "c"}}}
	if err := Save(p); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		held, asked string
		listed      int
	}{
		{"a b c", "", 0}, // none read yet, and none is to be asked
		{"b", "a c", 2},  // b, never read, is still not asked
		{"a", "b c", 3},  // a, read before, keeps its models
		{"", "a b c", 3}, // none held
		{"a b c", "a b c", 3},
	} {
		clear(held)
		for _, k := range strings.Fields(c.held) {
			held[k] = true
		}
		asked = nil
		ctx, read := CountKeysRead(t.Context())
		_, err := p.Fetch(ctx)
		slices.Sort(asked)
		if got := strings.Join(asked, " "); got != c.asked {
			t.Errorf("held %q: asked %q, want %q", c.held, got, c.asked)
		}
		if n := len(keysListing(p, "all")); n != c.listed {
			t.Errorf("held %q: %d keys have a list, want %d", c.held, n, c.listed)
		}
		unread := 3 - len(strings.Fields(c.asked))
		if read.Keys != 3 || read.Unread != unread || unread > 0 != errors.Is(read.Err, errKeyResting) {
			t.Errorf("held %q: %+v, want %d not read for being held", c.held, *read, unread)
		}
		if (err != nil) != (c.asked == "") {
			t.Errorf("held %q: %v", c.held, err)
		}
	}
}

// A scheduled fetch in which no key's list was read waits its whole
// schedule: a try is a request a key, and before it was told a failure
// it waited so too.
func TestScheduledKeysNotReadWaitTheSchedule(t *testing.T) {
	autolistHome(t)
	t.Cleanup(forgetListsTried)
	forgetListsTried()
	r := newRelayList(t, "gpt-6")
	if err := Save(Provider{ID: "relay", Name: "Relay", Chat: r.srv.URL + "/v1", Key: "a", Keys: []KeyAccount{{Key: "b"}}, RefreshEvery: "6h"}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if got := refreshDueLists(context.Background(), now); !slices.Equal(got, []string{"relay"}) || r.asked.Load() != 2 {
		t.Fatalf("asked %v, %d keys", got, r.asked.Load())
	}
	r.srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		r.asked.Add(1)
		http.Error(w, "down", http.StatusBadGateway)
	})
	at := now.Add(7 * time.Hour)
	refreshDueLists(context.Background(), at)
	n := r.asked.Load()
	if n != 4 {
		t.Fatalf("%d requests, want the two keys asked again", n)
	}
	for _, d := range []time.Duration{listRetry, time.Hour, 5 * time.Hour} {
		if got := refreshDueLists(context.Background(), at.Add(d)); len(got) != 0 || r.asked.Load() != n {
			t.Errorf("asked %v again %s after no key's list was read", got, d)
		}
	}
	if got := refreshDueLists(context.Background(), at.Add(6*time.Hour)); !slices.Equal(got, []string{"relay"}) {
		t.Errorf("not asked again on its schedule: %v", got)
	}
}
