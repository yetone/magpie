package library

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// slowLibraryRemote is a Remote magpie on a slow link (#8502): it answers,
// and its Library's body is still coming when the reader's time runs out.
// With silent it is one asleep or offline: it never answers at all.
type slowLibraryRemote struct {
	sync.Mutex
	silent bool
	asks   int
}

func (f *slowLibraryRemote) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.Lock()
	f.asks++
	silent := f.silent
	f.Unlock()
	if !silent {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"prompts":[`))
		w.(http.Flusher).Flush()
	}
	<-r.Context().Done() // the rest never arrives in time
}

func (f *slowLibraryRemote) seen() int {
	f.Lock()
	defer f.Unlock()
	return f.asks
}

func slowRemote(t *testing.T, silent bool) *slowLibraryRemote {
	t.Helper()
	fake := &slowLibraryRemote{silent: silent}
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	sandbox(t)
	if err := provider.Save(provider.Provider{ID: "office", Name: "Office", Preset: provider.RemoteMagpiePreset, Chat: srv.URL, Key: "secret"}); err != nil {
		t.Fatal(err)
	}
	if _, err := SetBorrow("office", true); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		borrowRetries.succeeded("office")
		setBorrowNote("office", "")
		setSeenBorrow("office", "")
	})
	return fake
}

// borrowWithin is one round of the loop's read, its time limit cut to
// wait: the reply's headers come at once over loopback, so wait leaves
// them all the room a busy machine needs.
func borrowWithin(id string, wait time.Duration) {
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	borrowRemoteIfDue(ctx, id)
}

// #8502: a Library too large for its remote's link to send in time was
// read again every round, whole, and filled the link for days. A read
// whose reply was cut off waits before the next round's (5m, 30m, 3h,
// 18h, then a day), says so in the provider's note, and a read that
// works ends the wait.
func TestRemoteLibraryCutOffBacksOff(t *testing.T) {
	fake := slowRemote(t, false)
	wasNow := borrowRetries.now
	borrowRetries.now = func() time.Time { return time.Date(2026, 12, 2, 8, 0, 0, 0, time.UTC) }
	t.Cleanup(func() { borrowRetries.now = wasNow })

	var cut error
	wasUse := useRemoteLibrary
	useRemoteLibrary = func(ctx context.Context, id string) (*BorrowResult, error) {
		r, err := wasUse(ctx, id)
		cut = err
		return r, err
	}
	t.Cleanup(func() { useRemoteLibrary = wasUse })

	borrowWithin("office", 5*time.Second)
	if n := fake.seen(); n != 1 {
		t.Fatalf("%d reads, want 1", n)
	}
	if !provider.RemoteBodyCut(cut) {
		t.Fatalf("the slow remote's read isn't a cut-off reply: %v", cut)
	}
	if note := BorrowNote("office"); !strings.Contains(note, "next automatic retry in 5m0s") {
		t.Fatalf("the wait isn't in the provider note: %q", note)
	}
	borrowWithin("office", 5*time.Second)
	if n := fake.seen(); n != 1 {
		t.Fatalf("a cut-off Library was read again during its wait: %d reads", n)
	}

	// the schedule, from the same cut-off reply each time
	retryNow := func() {
		borrowRetries.Lock()
		state := borrowRetries.retries["office"]
		state.next = time.Time{}
		borrowRetries.retries["office"] = state
		borrowRetries.Unlock()
	}
	calls := 0
	useRemoteLibrary = func(context.Context, string) (*BorrowResult, error) {
		calls++
		return nil, cut
	}
	var waits []time.Duration
	for range 6 {
		if wait := borrowRetries.paused("office"); wait <= 0 {
			t.Fatal("the cut-off Library isn't waiting")
		} else {
			waits = append(waits, wait)
		}
		retryNow()
		borrowRemoteIfDue(context.Background(), "office")
	}
	want := []time.Duration{5 * time.Minute, 30 * time.Minute, 3 * time.Hour, 18 * time.Hour, 24 * time.Hour, 24 * time.Hour}
	if !slices.Equal(waits, want) {
		t.Fatalf("waits %v, want %v", waits, want)
	}

	retryNow()
	useRemoteLibrary = func(context.Context, string) (*BorrowResult, error) {
		calls++
		return &BorrowResult{}, nil
	}
	borrowRemoteIfDue(context.Background(), "office")
	if wait := borrowRetries.paused("office"); wait != 0 {
		t.Fatalf("a Library read again is still waiting: %v", wait)
	}
	if note := BorrowNote("office"); note != "" {
		t.Fatalf("a Library read again still warns: %q", note)
	}
	if calls != 7 {
		t.Fatalf("%d reads, want 7", calls)
	}

	// any other failure is read again each round, as before
	calls = 0
	useRemoteLibrary = func(context.Context, string) (*BorrowResult, error) {
		calls++
		return nil, errors.New("remote refused the key")
	}
	borrowRemoteIfDue(context.Background(), "office")
	borrowRemoteIfDue(context.Background(), "office")
	if calls != 2 {
		t.Fatalf("a refusal was waited out: %d reads", calls)
	}
	if wait := borrowRetries.paused("office"); wait != 0 {
		t.Fatalf("a refusal waits %v", wait)
	}
}

// A remote that never answered (asleep, offline) sent nothing over the
// link, so its time-out costs nothing to try again: it is read the next
// round, not a day later once it wakes.
func TestRemoteLibraryAsleepIsReadNextRound(t *testing.T) {
	fake := slowRemote(t, true)
	borrowWithin("office", 300*time.Millisecond)
	borrowWithin("office", 300*time.Millisecond)
	if n := fake.seen(); n != 2 {
		t.Fatalf("%d reads of a remote that never answered, want 2", n)
	}
	if wait := borrowRetries.paused("office"); wait != 0 {
		t.Fatalf("a remote that never answered waits %v", wait)
	}
	if note := BorrowNote("office"); strings.Contains(note, "next automatic retry") {
		t.Fatalf("note: %q", note)
	}
}
