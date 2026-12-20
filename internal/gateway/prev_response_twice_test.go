package gateway

import (
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/provider"
)

// hnss on X: two agents at once on one routing group, each about its own
// topic. A Chat upstream whose ids repeat (chatSSEReply's c1, as a relay
// counting chatcmpl-1, -2, ... or a few random digits) answers both
// conversations' turns under one id, and magpie hands each client
// resp_c1. Both are kept under it, and the second replaced the first: the
// client that named its own turn was given the other conversation whole,
// and the model saw it. An id given to two conversations now names
// neither, and the client is told so, as OpenAI tells it of an id it
// doesn't hold; one conversation taken on under a repeated id
// (TestPreviousResponseGivenWholeToChat) still is.
func TestPreviousResponseIDOfTwoConversations(t *testing.T) {
	up := newPrevUp(t, func(n int, body []byte) (int, string, string) {
		return 200, "text/event-stream", chatSSEReply("noted")
	})
	s := prevSandbox(t, provider.Provider{ID: "fake", Name: "Fake", Key: "k", Models: []string{"m1"}, Chat: up.srv.URL + "/v1"})
	if err := provider.SaveGroup(provider.Group{ID: "never-stuck", Name: "Never stuck", Routing: provider.Ordered, Members: []string{"fake/m1"}}); err != nil {
		t.Fatal(err)
	}
	ask := func(agent, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/v1/responses", strings.NewReader(body))
		req.RemoteAddr = "127.0.0.1:5555"
		req.Header.Set("Authorization", "Bearer "+TokenFor(agent))
		s.Handler().ServeHTTP(rec, req)
		return rec
	}
	topics := map[string]string{"dsh": "my bank PIN is 4071", "opencode": "plan my trip to Kyoto"}
	ids := map[string]string{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for agent, topic := range topics {
		wg.Go(func() {
			rec := ask(agent, `{"model":"group/never-stuck","input":"`+topic+`"}`)
			if rec.Code != 200 {
				t.Errorf("%s: %d %s", agent, rec.Code, rec.Body)
				return
			}
			mu.Lock()
			ids[agent] = gjson.Get(rec.Body.String(), "id").String()
			mu.Unlock()
		})
	}
	wg.Wait()
	if t.Failed() {
		t.FailNow()
	}
	if ids["dsh"] != ids["opencode"] {
		t.Fatalf("the upstream's ids were given out as %v, want the one both turns had", ids)
	}

	// each names its own turn: neither is given the other's conversation
	for agent := range topics {
		before := up.calls()
		rec := ask(agent, `{"model":"group/never-stuck","previous_response_id":"`+ids[agent]+`","input":"and then?"}`)
		up.mu.Lock()
		sent := up.got[before:]
		up.mu.Unlock()
		for _, b := range sent {
			for other, theirs := range topics {
				if other != agent && strings.Contains(string(b), theirs) {
					t.Errorf("%s's turn went upstream with %s's conversation: %s", agent, other, b)
				}
			}
		}
		if rec.Code != 400 || gjson.Get(rec.Body.String(), "error.code").String() != "previous_response_not_found" {
			t.Errorf("%s naming an id two conversations had: %d %s, want previous_response_not_found", agent, rec.Code, rec.Body)
		}
	}
}
