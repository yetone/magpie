package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// judgedUp is a server whose provider answers each turn with a response of
// its own id, resp_u1 on, and how a test asks it: naming prev where it isn't
// empty, until ctx is done.
func judgedUp(t *testing.T) (*Server, *prevUp, func(ctx context.Context, prev, input string) *httptest.ResponseRecorder) {
	t.Helper()
	u := newPrevUp(t, func(n int, _ []byte) (int, string, string) {
		return 200, "application/json", fmt.Sprintf(`{"id":"resp_u%d","object":"response","status":"completed",`+
			`"output":[{"type":"message","id":"m","role":"assistant","content":[{"type":"output_text","text":"OK"}]}],`+
			`"usage":{"input_tokens":1,"output_tokens":1,"total_tokens":2}}`, n)
	})
	s := prevSandbox(t, provider.Provider{ID: "fake", Name: "Fake", Key: "k", Responses: u.srv.URL + "/v1", Models: []string{"m1"}})
	h := s.Handler()
	return s, u, func(ctx context.Context, prev, input string) *httptest.ResponseRecorder {
		body := `{"model":"fake/m1","input":` + input
		if prev != "" {
			body += `,"previous_response_id":"` + prev + `"`
		}
		r := httptest.NewRequest("POST", "/v1/responses", strings.NewReader(body+"}")).WithContext(ctx)
		r.RemoteAddr = "127.0.0.1:5555"
		r.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec
	}
}

// TestPreviousResponseConversationIsJudged: a conversation put back for the
// response a request names is judged as the same one sent whole is, by its
// bytes and by its values, and the provider isn't asked with one over them.
func TestPreviousResponseConversationIsJudged(t *testing.T) {
	for _, c := range []struct{ name, input, says string }{
		{"bytes", `"` + strings.Repeat("some words ", 15<<10) + `"`, "over magpie's gateway limit of 256 KB"},
		{"values", "[" + manyOf("0", 300_000) + "]", "JSON values"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, u, ask := judgedUp(t)
			if c.name == "bytes" {
				s.requestLimits.body = 256 << 10
			}
			ctx := t.Context()
			if rec := ask(ctx, "", c.input); rec.Code != 200 {
				t.Fatalf("the first turn: %d %.300s", rec.Code, rec.Body)
			}
			rec := ask(ctx, "resp_u1", c.input)
			if rec.Code != http.StatusRequestEntityTooLarge || !strings.Contains(rec.Body.String(), c.says) {
				t.Errorf("a turn that takes the conversation over the limit: %d %.300s", rec.Code, rec.Body)
			}
			if n := u.calls(); n != 1 {
				t.Errorf("the provider was asked %d times, want once", n)
			}
			// one that stays under goes on, the conversation whole
			if rec := ask(ctx, "resp_u1", `"hi"`); rec.Code != 200 {
				t.Errorf("a small turn after it: %d %.300s", rec.Code, rec.Body)
			}
		})
	}
}

// TestPreviousResponseConversationTakesRoom: the conversation put back takes
// room as a body of its size does, however few bytes named it.
func TestPreviousResponseConversationTakesRoom(t *testing.T) {
	_, u, ask := judgedUp(t)
	ctx, done := context.WithCancel(t.Context())
	defer done()
	if rec := ask(ctx, "", `"`+strings.Repeat("some words ", 400<<10)+`"`); rec.Code != 200 {
		t.Fatalf("the first turn: %d %.300s", rec.Code, rec.Body)
	}
	was, wasWait := bodyRoom, bodyRoomWait
	bodyRoom, bodyRoomWait = roomOf(64<<20), 50*time.Millisecond
	t.Cleanup(func() { bodyRoom, bodyRoomWait = was, wasWait })
	hold, letGo := context.WithCancel(t.Context())
	defer letGo()
	if err := bodyRoom.take(hold, 62<<20); err != nil {
		t.Fatal(err)
	}
	if rec := ask(ctx, "resp_u1", `"hi"`); rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "request bodies at once") {
		t.Errorf("with no room for the conversation: %d %.300s", rec.Code, rec.Body)
	}
	if n := u.calls(); n != 1 {
		t.Errorf("the provider was asked %d times, want once", n)
	}
	letGo()
	soon(t, "the room given back", func() bool { return roomHeld(bodyRoom) == 0 })
	if rec := ask(ctx, "resp_u1", `"hi"`); rec.Code != 200 {
		t.Errorf("with room: %d %.300s", rec.Code, rec.Body)
	}
}

// TestBodyGrownOnItsWayTakesRoomOnce: a request that holds room asks for more
// under a context made of its own, as serveAgent's is, and is one request:
// were it two, it would wait for itself.
func TestBodyGrownOnItsWayTakesRoomOnce(t *testing.T) {
	wasWait := bodyRoomWait
	bodyRoomWait = 50 * time.Millisecond
	t.Cleanup(func() { bodyRoomWait = wasWait })
	b := roomOf(64 << 20)
	ctx, done := context.WithCancel(t.Context())
	defer done()
	if err := b.take(ctx, 40<<20); err != nil {
		t.Fatal(err)
	}
	type key struct{}
	if err := b.take(context.WithValue(ctx, key{}, 1), 50<<20); err != nil {
		t.Errorf("the request's own room kept it out: %v", err)
	}
	if held := roomHeld(b); held != 50<<20 {
		t.Errorf("%d MiB held, want 50", held>>20)
	}
	done()
	soon(t, "the room given back", func() bool { return roomHeld(b) == 0 })
}

// TestPrevStoreCountsItsLists: what a kept turn takes beside its items'
// bytes counts toward the cap too: its own list of the whole conversation,
// and itself.
func TestPrevStoreCountsItsLists(t *testing.T) {
	const cap = 8 << 20
	items := make([]json.RawMessage, 40_000)
	for i := range items {
		items[i] = json.RawMessage(`0`)
	}
	for _, c := range []struct {
		name      string
		items     []json.RawMessage
		turns, at int
	}{
		// ~1 MB of list a turn, one byte added
		{"long lists", items, 60, 8},
		{"many turns", items[:1], 40_000, 1 << 14},
	} {
		t.Run(c.name, func(t *testing.T) {
			st := newPrevStore(cap, prevTTL)
			var first int
			for i := range c.turns {
				st.put(&prevTurn{key: prevKey{"s", fmt.Sprintf("resp_%06d", i)}, items: c.items, own: 1})
				if i == c.turns/2 {
					first = len(st.m)
				}
			}
			if n := len(st.m); n == 0 || n > c.at {
				t.Errorf("%d turns kept in %d MiB, want at most %d", n, cap>>20, c.at)
			} else if n != first {
				t.Errorf("%d turns kept, %d halfway: what goes isn't taken off as it was counted", n, first)
			}
			if _, ok := st.get(prevKey{"s", fmt.Sprintf("resp_%06d", c.turns-1)}); !ok {
				t.Error("the newest turn isn't kept")
			}
		})
	}
}
