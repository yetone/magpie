package gateway

import (
	"net/http"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

func TestGroupFailsOverPersistentBodyArrivalTimeoutWithoutResting(t *testing.T) {
	fresh(t)
	first := &scripted{replies: []reply{{http.StatusBadRequest, "", bodyArrivalError}}}
	next := &scripted{replies: []reply{{http.StatusOK, "text/event-stream", chatStreamOK}}}
	scriptedOn(t, "commandcode", provider.Chat, first)
	scriptedOn(t, "b", provider.Chat, next)
	if err := provider.SaveGroup(provider.Group{
		Name:    "G",
		Members: []string{"commandcode/m", "b/m"},
		Routing: provider.Ordered,
	}); err != nil {
		t.Fatal(err)
	}

	s := New()
	code, body := postAs(t, s, "", `{"model":"group/g","stream":true,"messages":[{"role":"user","content":"hi"}]}`)
	if code != http.StatusOK || next.n != 1 || !strings.Contains(body, "from b") {
		t.Fatalf("status %d, calls first=%d next=%d: %s", code, first.n, next.n, body)
	}
	route := s.trace.routes[len(s.trace.routes)-1]
	if len(route.Tries) < 2 {
		t.Fatalf("expected a timeout followed by a successful attempt, got %+v", route.Tries)
	}
	for _, attempt := range route.Tries[:len(route.Tries)-1] {
		if attempt.Status != http.StatusBadRequest || attempt.Fail != failOther || attempt.Rest != nil {
			t.Fatalf("expected the timeout to leave the first member available, got %+v", attempt)
		}
	}
}
