package gateway

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// manyOf is n of one, as a JSON array's elements.
func manyOf(one string, n int) string {
	return strings.TrimSuffix(strings.Repeat(one+",", n), ",")
}

// heldAnswering is what the gateway answers one request, and the most it held
// while it did.
func heldAnswering(path, body string, header http.Header) (*httptest.ResponseRecorder, uint64) {
	h := New().Handler()
	w := httptest.NewRecorder()
	held := mostHeld(func() {
		r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		r.RemoteAddr, r.Host = "127.0.0.1:50123", "127.0.0.1:3425"
		for k, v := range header {
			r.Header[k] = v
		}
		h.ServeHTTP(w, r)
	})
	return w, held
}

// What a request holds goes by its JSON values as much as by its bytes:
// two bytes an element, a conversation of a million empty items took
// hundreds of bytes for each, 12.5 GiB for one of 32 MiB, and next to
// nothing on the wire once compressed. No provider takes so many, so it is
// refused before anything is made of it, whoever reads the body.
func TestManySmallValuesAreRefused(t *testing.T) {
	if inOwnProcess(t) {
		return
	}
	const n = 1 << 20
	conversation := `{"model":"fake/m1","stream":true,"input":[` + manyOf("0", n) + `]}`
	for _, c := range []struct {
		name, path, body string
		zipped           bool
	}{
		{"responses items", "/v1/responses", conversation, false},
		{"responses items compressed", "/v1/responses", conversation, true},
		{"responses parts", "/v1/responses", `{"model":"fake/m1","stream":true,"input":[{"type":"message","role":"user","content":[` + manyOf("{}", n) + `]}]}`, false},
		{"chat messages", "/v1/chat/completions", `{"model":"fake/m1","stream":true,"messages":[` + manyOf("{}", n) + `]}`, false},
		{"chat parts", "/v1/chat/completions", `{"model":"fake/m1","stream":true,"messages":[{"role":"user","content":[` + manyOf("{}", n) + `]}]}`, false},
		{"messages", "/v1/messages", `{"model":"fake/m1","stream":true,"max_tokens":5,"messages":[` + manyOf("{}", n) + `]}`, false},
		{"the chat page's", ChatPagePath + "/anthropic/v1/messages", `{"messages":[` + manyOf("{}", n) + `]}`, false},
		{"an artifact's model call", ArtifactPagePath + "a/" + artifactAPIDir + "sample", `{"t":"x","messages":[` + manyOf("{}", n) + `]}`, false},
		{"an artifact's voice call", ArtifactPagePath + "a/" + artifactAPIDir + "call", `{"t":"x","history":[` + manyOf("{}", n) + `]}`, false},
		{"an artifact's own version", ArtifactPagePath + "a/" + artifactAPIDir + "publish", `{"t":"x","files":[` + manyOf("{}", n) + `]}`, false},
		{"usage records", "/v1/magpie/usage/requests", `[` + manyOf("0", n) + `]`, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			fresh(t)
			u := &respUp{}
			sockUp(t, u)
			body, header := c.body, http.Header{"Content-Type": {"application/json"}}
			if c.zipped {
				body = string(gzipped(t, body))
				header.Set("Content-Encoding", "gzip")
			}
			w, held := heldAnswering(c.path, body, header)
			t.Logf("%d KiB sent, %d MiB held: %d %.200s", len(body)>>10, held>>20, w.Code, w.Body)
			if w.Code != http.StatusRequestEntityTooLarge || !strings.Contains(w.Body.String(), "JSON values") {
				t.Errorf("answered %d %.300s", w.Code, w.Body)
			}
			if u.calls() > 0 {
				t.Error("the provider was asked")
			}
			if held > 60<<20 {
				t.Errorf("%d MiB held for a request of %d MiB", held>>20, len(c.body)>>20)
			}
		})
	}
}

// A frame of a Responses socket is a request's body too, a warmup's and
// one of no kind the gateway answers.
func TestManySmallValuesOnASocketAreRefused(t *testing.T) {
	if inOwnProcess(t) {
		return
	}
	fresh(t)
	u := &respUp{}
	sockUp(t, u)
	_, ts := sockServer(t)
	c, _, err := dialSock(t, ts, "/v1/responses", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, extra := range [][]string{nil, {`"generate":false`}} {
		frame := create("", manyOf("0", 1<<20), extra...)
		var kind, said string
		held := mostHeld(func() {
			got := last(c.turn(frame))
			kind, said = got.Get("type").String(), got.Raw
		})
		t.Logf("%v: %d MiB held: %.200s", extra, held>>20, said)
		if kind != "error" || !strings.Contains(said, "JSON values") || !strings.Contains(said, "413") {
			t.Errorf("%v: answered %.300s", extra, said)
		}
		if held > 60<<20 {
			t.Errorf("%v: %d MiB held for a frame of 2 MiB", extra, held>>20)
		}
	}
	if u.calls() > 0 {
		t.Error("the provider was asked")
	}
	if got := last(c.turn(create("", userHi))); got.Get("type").String() != "response.completed" {
		t.Fatalf("the turn after: %.300s", got.Raw)
	}
}

// Fewer than are refused still take the room they will need, not their
// length's: 1 MB of them passed as a small body, however many at once.
func TestManySmallValuesWaitForRoom(t *testing.T) {
	fresh(t)
	u := &respUp{}
	sockUp(t, u)
	was, wasWait := bodyRoom, bodyRoomWait
	bodyRoom, bodyRoomWait = roomOf(64<<20), 50*time.Millisecond
	t.Cleanup(func() { bodyRoom, bodyRoomWait = was, wasWait })
	h := New().Handler()
	ask := func(input string) int {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		r := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(`{"model":"fake/m1","stream":true,"input":[`+input+`]}`))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r.WithContext(ctx))
		return w.Code
	}
	hold, end := context.WithCancel(context.Background())
	defer end()
	if err := bodyRoom.take(hold, 50<<20); err != nil {
		t.Fatal(err)
	}
	many := manyOf("{}", 200_000)
	if code := ask(many); code != http.StatusServiceUnavailable {
		t.Errorf("200,000 items, %d KiB, with 14 MiB of room left: answered %d", len(many)>>10, code)
	}
	if u.calls() > 0 {
		t.Error("the provider was asked")
	}
	// a turn of the same length whose text is text passes, as it did
	if code := ask(`{"type":"message","role":"user","content":[{"type":"input_text","text":"` + strings.Repeat("a, ", len(many)/3) + `"}]}`); code != http.StatusOK {
		t.Errorf("an ordinary turn of %d KiB: answered %d", len(many)>>10, code)
	}
}

// The same on sockets, whose room is of its own: frames far shorter than it
// are more than it holds when they are all small values.
func TestManySmallValuesShareTheSocketsRoom(t *testing.T) {
	fresh(t)
	u, open := waitingUp(t)
	sockUp(t, u)
	s, ts := sockServer(t)
	s.requestLimits.body = 16 << 20
	many := create("", manyOf("{}", 200_000))
	var cs []*sockClient
	for range 3 {
		c, _, err := dialSock(t, ts, "/v1/responses", nil)
		if err != nil {
			t.Fatal(err)
		}
		cs = append(cs, c)
	}
	// 25 MiB for each, of the 32 the sockets share
	cs[0].send(many)
	soon(t, "a turn to reach the provider", func() bool { return u.calls() == 1 })
	go cs[1].c.Write(context.Background(), websocket.MessageText, []byte(many))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, _, err := cs[1].c.Read(ctx); websocket.CloseStatus(err) != websocket.StatusTryAgainLater {
		t.Errorf("a second frame of 200,000 items: %v", err)
	}
	cs[2].send(create("", userHi))
	soon(t, "a small turn to reach the provider", func() bool { return u.calls() == 2 })
	open()
	if got, err := cs[0].until("response.completed", "error"); err != nil || last(got).Get("type").String() != "response.completed" {
		t.Errorf("the turn being answered: %v", err)
	}
}

// Room a request needs beyond what it holds is waited for as any other: it
// was added whether there was any or not. It goes ahead of those holding
// nothing, and requests that all wait for more don't wait for each other.
func TestBodyRoomGrowthWaits(t *testing.T) {
	b := roomOf(64 << 20)
	ctx := func() (context.Context, context.CancelFunc) { return context.WithCancel(context.Background()) }
	first, endFirst := ctx()
	second, endSecond := ctx()
	third, endThird := ctx()
	defer endFirst()
	defer endSecond()
	defer endThird()
	for _, c := range []context.Context{first, second} {
		if err := b.take(c, 20<<20); err != nil {
			t.Fatal(err)
		}
	}
	thirdIn := taking(b, third, 30<<20)
	waitQueued(t, b, 1)
	secondIn := taking(b, second, 50<<20)
	deadline := time.Now().Add(10 * time.Second)
	for {
		b.mu.Lock()
		n := len(b.queue)
		b.mu.Unlock()
		if n == 2 {
			break
		}
		if h := roomHeld(b); h > 64<<20 || time.Now().After(deadline) {
			t.Fatalf("held = %d MiB of 64 with a request that asked for more let in", h>>20)
		}
		time.Sleep(time.Millisecond)
	}
	// the first asks for more too: neither is served, so the one that asked
	// first is let in
	firstIn := taking(b, first, 50<<20)
	if err := <-secondIn; err != nil {
		t.Fatal(err)
	}
	if h := roomHeld(b); h != 70<<20 {
		t.Fatalf("held = %d MiB, want the 50 of the second and the 20 the first has", h>>20)
	}
	endSecond()
	if err := <-firstIn; err != nil {
		t.Fatal(err)
	}
	select {
	case <-thirdIn:
		t.Fatal("30 MiB let in beside 50 of 64")
	case <-time.After(20 * time.Millisecond):
	}
	endFirst()
	if err := <-thirdIn; err != nil {
		t.Fatal(err)
	}
	if h := roomHeld(b); h != 30<<20 {
		t.Fatalf("held = %d MiB, want 30", h>>20)
	}
}

// A batch of texts sent to an embeddings model as token ids is a value a
// token, passed on as it came.
func TestManyTokenIDsAreEmbedded(t *testing.T) {
	fresh(t)
	u := &respUp{}
	sockUp(t, u)
	w, held := heldAnswering("/v1/embeddings", `{"model":"fake/m1","input":[`+manyOf("1", 1<<20)+`]}`, nil)
	t.Logf("%d MiB held: %d %.200s", held>>20, w.Code, w.Body)
	if u.calls() != 1 || w.Code == http.StatusRequestEntityTooLarge {
		t.Errorf("a million token ids: %d calls, answered %d %.300s", u.calls(), w.Code, w.Body)
	}
}

// An MCP server of magpie's reads its messages the same way.
func TestManySmallValuesToAnMCPServer(t *testing.T) {
	fresh(t)
	body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"x","arguments":{"x":[` + manyOf("0", 1<<20) + `]}}}`
	r := httptest.NewRequest(http.MethodPost, "/mcp/x", bytes.NewReader([]byte(body)))
	w := httptest.NewRecorder()
	if _, ok := readMCPBody(w, r, 32<<20); ok || w.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("read: %v, answered %d %.300s", ok, w.Code, w.Body)
	}
}
