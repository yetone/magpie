package gateway

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/tidwall/gjson"
)

// waitingUp is a Responses upstream that answers each turn once let go.
func waitingUp(t *testing.T) (*respUp, func()) {
	t.Helper()
	gate := make(chan struct{})
	open := sync.OnceFunc(func() { close(gate) })
	t.Cleanup(open)
	u := &respUp{}
	u.reply = func(w http.ResponseWriter, r *http.Request, n int) {
		select {
		case <-gate:
		case <-r.Context().Done():
			return
		}
		(&respUp{}).ServeHTTP(w, r)
	}
	return u, open
}

func warmupOf(prev string, size int) string {
	return create(prev, `{"type":"message","role":"user","content":[{"type":"input_text","text":"`+strings.Repeat("a", size)+`"}]}`, `"generate":false`)
}

// What a client sends while a turn is answered waits for it, and was held
// whatever it came to: a socket with one long turn could be sent frames
// until magpie's memory was gone. Past what a socket holds of them, the
// rest stay unread until the turn has ended, and are answered then.
func TestResponsesSocketQueueIsBounded(t *testing.T) {
	if inOwnProcess(t) {
		return
	}
	fresh(t)
	u, open := waitingUp(t)
	sockUp(t, u)
	_, ts := sockServer(t)
	c, _, err := dialSock(t, ts, "/v1/responses", nil)
	if err != nil {
		t.Fatal(err)
	}
	c.send(create("", userHi))
	soon(t, "the turn to reach the provider", func() bool { return u.calls() == 1 })

	const frames, each = 40, 8 << 20
	frame := []byte(`{"type":"response.append","pad":"` + strings.Repeat("a", each) + `"}`)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	var sent atomic.Int32
	wrote := make(chan error, 1)
	held := mostHeld(func() {
		go func() {
			for range frames {
				if err := c.c.Write(ctx, websocket.MessageText, frame); err != nil {
					wrote <- err
					return
				}
				sent.Add(1)
			}
			wrote <- nil
		}()
		// until all are taken, or none is for a while
		for last, since := int32(0), time.Now(); sent.Load() < frames && time.Since(since) < 3*time.Second; time.Sleep(20 * time.Millisecond) {
			if n := sent.Load(); n != last {
				last, since = n, time.Now()
			}
		}
	})
	t.Logf("%d of %d frames of %d MiB taken during the turn, %d MiB held", sent.Load(), frames, each>>20, held>>20)
	if held > 160<<20 {
		t.Errorf("a socket holds %d MiB of frames sent during a turn", held>>20)
	}
	open()
	if _, err := c.until("response.completed"); err != nil {
		t.Fatal(err)
	}
	for i := range frames {
		if _, err := c.until("error"); err != nil {
			t.Fatalf("frame %d wasn't answered: %v", i, err)
		}
	}
	if err := <-wrote; err != nil {
		t.Fatal(err)
	}
	if got := last(c.turn(create("", userMore))); got.Get("type").String() != "response.completed" {
		t.Fatalf("the turn after: %s", got.Raw)
	}
}

// A warmup asks the provider nothing, so the limit an HTTP body has judged
// no conversation made of them: each added to the last, without end.
func TestResponsesSocketConversationIsBounded(t *testing.T) {
	fresh(t)
	sockUp(t, &respUp{})
	s, ts := sockServer(t)
	s.requestLimits.body = 8 << 20
	c, _, err := dialSock(t, ts, "/v1/responses", nil)
	if err != nil {
		t.Fatal(err)
	}
	prev := ""
	for i := range 2 {
		got := last(c.turn(warmupOf(prev, 3<<20)))
		if prev = got.Get("response.id").String(); got.Get("type").String() != "response.completed" || prev == "" {
			t.Fatalf("warmup %d: %.300s", i, got.Raw)
		}
	}
	got := last(c.turn(warmupOf(prev, 3<<20)))
	if got.Get("type").String() != "error" || got.Get("status").Int() != http.StatusRequestEntityTooLarge || !strings.Contains(got.Raw, "limit of 8 MB") {
		t.Fatalf("a conversation of 9 MiB under a limit of 8: %.300s", got.Raw)
	}
	// what was held before is still held
	if got := last(c.turn(create(prev, userMore))); got.Get("type").String() != "response.completed" {
		t.Fatalf("the turn after: %.300s", got.Raw)
	}
}

// Each socket held its last conversations for as long as it was open,
// whatever they came to over all of them. Over what sockets hold together,
// the one idle the longest forgets its own, and its client is told so as
// it is for any reply not held.
func TestResponsesSocketsShareOneRoom(t *testing.T) {
	fresh(t)
	u := &respUp{}
	sockUp(t, u)
	s, ts := sockServer(t)
	s.requestLimits.body = 8 << 20
	const sockets = 12
	var cs []*sockClient
	var ids []string
	held := mostHeld(func() {
		for i := range sockets {
			c, _, err := dialSock(t, ts, "/v1/responses", nil)
			if err != nil {
				t.Fatal(err)
			}
			got := last(c.turn(warmupOf("", 6<<20)))
			if got.Get("type").String() != "response.completed" {
				t.Fatalf("socket %d: %.300s", i, got.Raw)
			}
			cs, ids = append(cs, c), append(ids, got.Get("response.id").String())
		}
	})
	t.Logf("%d idle sockets of 6 MiB each: %d MiB held at most", sockets, held>>20)
	if got := last(cs[0].turn(create(ids[0], userMore))); got.Get("error.code").String() != "previous_response_not_found" {
		t.Errorf("the first socket's conversation is held yet: %.300s", got.Raw)
	}
	if got := last(cs[sockets-1].turn(create(ids[sockets-1], userMore))); got.Get("type").String() != "response.completed" || len(u.body(0)) < 6<<20 {
		t.Errorf("the last socket's isn't: %.300s", got.Raw)
	}
	// told so, a client sends it whole
	if got := last(cs[0].turn(create("", userHi+","+userMore))); got.Get("type").String() != "response.completed" {
		t.Errorf("the first socket's next turn: %.300s", got.Raw)
	}
}

// Requests in flight on sockets are held whole beside each other. One more
// than there is room for closes its own socket, to be asked again, and
// neither the turns being answered nor a small one.
func TestResponsesSocketsFramesShareTheRoom(t *testing.T) {
	fresh(t)
	u, open := waitingUp(t)
	sockUp(t, u)
	s, ts := sockServer(t)
	s.requestLimits.body = 8 << 20
	dial := func() *sockClient {
		t.Helper()
		c, _, err := dialSock(t, ts, "/v1/responses", nil)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	big := create("", strings.Replace(userHi, "hi", strings.Repeat("a", 6<<20), 1))
	a, b, over, small := dial(), dial(), dial(), dial()
	a.send(big)
	b.send(big)
	soon(t, "two turns to reach the provider", func() bool { return u.calls() == 2 })
	go over.c.Write(context.Background(), websocket.MessageText, []byte(big))
	small.send(create("", userHi))
	soon(t, "the small turn to reach the provider", func() bool { return u.calls() >= 3 })
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_, _, err := over.c.Read(ctx)
	if got := websocket.CloseStatus(err); got != websocket.StatusTryAgainLater {
		t.Errorf("a third big turn: closed %v (%v), want %v", got, err, websocket.StatusTryAgainLater)
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		t.Error("the third is held too")
	}
	open()
	for i, c := range []*sockClient{a, b, small} {
		if got, err := c.until("response.completed", "error"); err != nil || last(got).Get("type").String() != "response.completed" {
			t.Errorf("turn %d: %v", i, err)
		}
	}
	// and there is room again, once the turns' ends are noted here, which is
	// after their clients have them
	soon(t, "room for a big turn", func() bool {
		c := dial()
		c.send(big)
		got, err := c.until("response.completed", "error")
		return err == nil && last(got).Get("type").String() == "response.completed"
	})
}

// A reply's items are held for the turn that may continue it, and were
// whatever they came to: a provider that kept sending them had magpie hold
// each reply whole on every socket. One longer than a conversation may be
// is passed on, and not kept: the next turn is asked for whole.
func TestResponsesSocketLongReplyIsNotKept(t *testing.T) {
	if inOwnProcess(t) {
		return
	}
	fresh(t)
	items := 96
	if raceOn {
		items = 24 // half a second each on CI: past the limit, too few to measure
	}
	item := `{"type":"message","role":"assistant","content":[{"type":"output_text","text":"` + strings.Repeat("a", 1<<20) + `"}]}`
	gate := make(chan struct{})
	open := sync.OnceFunc(func() { close(gate) })
	t.Cleanup(open)
	u := &respUp{reply: func(w http.ResponseWriter, r *http.Request, n int) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: {\"type\":\"response.created\",\"response\":{\"id\":\"resp_long\",\"status\":\"in_progress\"}}\n\n")
		for i := range items {
			fmt.Fprintf(w, "data: {\"type\":\"response.output_item.done\",\"output_index\":%d,\"item\":%s}\n\n", i, item)
		}
		w.(http.Flusher).Flush()
		select {
		case <-gate:
		case <-r.Context().Done():
			return
		}
		fmt.Fprintf(w, "data: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_long\",\"status\":\"completed\",\"output\":[]}}\n\n")
	}}
	sockUp(t, u)
	s, ts := sockServer(t)
	s.requestLimits.body = 4 << 20
	c, _, err := dialSock(t, ts, "/v1/responses", nil)
	if err != nil {
		t.Fatal(err)
	}
	c.c.SetReadLimit(-1)
	live := func() uint64 {
		runtime.GC()
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		return m.HeapAlloc
	}
	before := live()
	c.send(create("", userHi))
	got := 0
	// upTo reads until n items have come, or the reply has ended
	upTo := func(n int) {
		for got < n {
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			_, b, err := c.c.Read(ctx)
			cancel()
			if err != nil {
				t.Fatalf("after %d items: %v", got, err)
			}
			switch gjson.GetBytes(b, "type").String() {
			case "response.output_item.done":
				got++
			case "response.completed", "error":
				return
			}
		}
	}
	upTo(items - 4) // the last events wait for what follows them
	held := live() - before
	t.Logf("%d items of 1 MiB so far: %d MiB held", got, held>>20)
	if held > 60<<20 && !raceOn {
		t.Errorf("%d MiB held for a reply of %d so far", held>>20, got)
	}
	open()
	upTo(items + 1)
	if got != items {
		t.Errorf("%d of %d items came", got, items)
	}
	if e := last(c.turn(create("resp_long", userMore))); e.Get("error.code").String() != "previous_response_not_found" {
		t.Errorf("a turn after it: %.300s", e.Raw)
	}
}

// The ids a reply gives itself are held to name it by when it is
// interrupted, and each was looked for in all the others: a stream of
// events with an id each took a time that grew with their square.
func TestResponsesSocketManyReplyIDs(t *testing.T) {
	const ids = 120_000
	run := &socketTurnRun{}
	w := &socketTurnWriter{run: run}
	start := time.Now()
	for i := range ids {
		w.note(fmt.Sprintf("resp_%032d", i))
	}
	took := time.Since(start)
	t.Logf("%d ids in %s", ids, took.Round(time.Millisecond))
	if took > 2*time.Second {
		t.Errorf("%d ids took %s", ids, took)
	}
	if !run.interrupt(fmt.Sprintf("resp_%032d", ids-1)) {
		t.Error("the reply isn't known by the id it gave last")
	}
}

// A frame that comes as a turn ends waits for the room that turn gives
// back, and is answered: its socket was closed at once, though the client
// asked after it had read a whole reply.
func TestResponsesSocketsFrameWaitsForRoom(t *testing.T) {
	fresh(t)
	u, open := waitingUp(t)
	sockUp(t, u)
	s, ts := sockServer(t)
	s.requestLimits.body = 8 << 20
	was := socketRoomWait
	t.Cleanup(func() { socketRoomWait = was })
	socketRoomWait = 30 * time.Second
	dial := func() *sockClient {
		t.Helper()
		c, _, err := dialSock(t, ts, "/v1/responses", nil)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	big := create("", strings.Replace(userHi, "hi", strings.Repeat("a", 6<<20), 1))
	a, b, next := dial(), dial(), dial()
	a.send(big)
	b.send(big)
	soon(t, "two turns to reach the provider", func() bool { return u.calls() == 2 })
	go next.c.Write(context.Background(), websocket.MessageText, []byte(big))
	soon(t, "the third to fill the room", func() bool {
		s.sockets.mu.Lock()
		defer s.sockets.mu.Unlock()
		return s.sockets.held > 2*s.requestLimits.body-1<<20 // less than a frame's next step is left
	})
	time.Sleep(50 * time.Millisecond) // for the old code to close it
	open()
	for i, c := range []*sockClient{a, b, next} {
		if got, err := c.until("response.completed", "error"); err != nil || last(got).Get("type").String() != "response.completed" {
			t.Errorf("turn %d: %v", i, err)
		}
	}
}
