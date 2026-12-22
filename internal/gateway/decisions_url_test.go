package gateway

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// withDecisions saves provider id with its Decisions URL set to url.
func withDecisions(t *testing.T, id, url string) {
	t.Helper()
	p, err := provider.Find(id)
	if err != nil {
		t.Fatal(err)
	}
	p.Decisions = url
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}
}

// #5749 (shin4; IceCodeNew's reference test): an OpenAI key with a
// Decisions URL of its own is asked there, a pasted /decisions and a
// trailing slash dropped, on /v1/decisions and on /v1/systemone; cleared,
// it is asked where its chat is again.
func TestDecisionsURLAsksThere(t *testing.T) {
	openai, _ := decidingProviders(t)
	own := &decider{}
	ou := httptest.NewServer(http.StripPrefix("/separate", own))
	t.Cleanup(ou.Close)
	withDecisions(t, "openai", ou.URL+"/separate/v1/decisions/")
	code, raw := postJSON(t, New(), "/v1/decisions", decisionAsked("openai/gpt-6-luna"))
	if code != 200 || !strings.Contains(raw, "visible_damage") {
		t.Fatalf("explicit base: %d %s", code, raw)
	}
	code, raw = sendTo(New(), "/v1/systemone", `{"model":"openai/gpt-6-luna","state":"x","questions":{"visible_damage":{"type":"noul","instructions":"Is there visible damage?"}}}`)
	if code != 200 {
		t.Fatalf("systemone: %d %s", code, raw)
	}
	hits := own.all()
	if len(hits) != 2 || len(openai.all()) != 0 {
		t.Fatalf("own %+v, shared %+v", hits, openai.all())
	}
	for _, h := range hits {
		if h.path != "/v1/decisions" || h.auth != "Bearer sk-openai" {
			t.Fatalf("own asked %+v", h)
		}
	}
	withDecisions(t, "openai", "")
	if code, raw := postJSON(t, New(), "/v1/decisions", decisionAsked("openai/gpt-6-luna")); code != 200 || len(openai.all()) != 1 || len(own.all()) != 2 {
		t.Fatalf("cleared: %d %s, shared %d, own %d", code, raw, len(openai.all()), len(own.all()))
	}
}

// A relay's key for chat with OpenAI's Decisions API set beside it
// (shin4's case in #5749) is asked there, with its own key, and never at
// its chat host; without one the relay is refused as it always was.
func TestDecisionsURLBesideRelayChat(t *testing.T) {
	openai, other := decidingProviders(t)
	own := &decider{}
	ou := httptest.NewServer(own)
	t.Cleanup(ou.Close)
	if code, raw := postJSON(t, New(), "/v1/decisions", decisionAsked("relay/gpt-6-luna")); code == 200 {
		t.Fatalf("a relay with no Decisions URL served: %s", raw)
	}
	withDecisions(t, "relay", ou.URL+"/v1")
	code, raw := postJSON(t, New(), "/v1/decisions", decisionAsked("relay/gpt-6-luna"))
	if code != 200 || !strings.Contains(raw, "visible_damage") {
		t.Fatalf("relay with Decisions URL: %d %s", code, raw)
	}
	hits := own.all()
	if len(hits) != 1 || hits[0].path != "/v1/decisions" || hits[0].auth != "Bearer relay-key" || len(other.all()) != 0 || len(openai.all()) != 0 {
		t.Fatalf("own %+v, relay's chat host %+v, OpenAI %+v", hits, other.all(), openai.all())
	}
}

// A routing classifier set to a relay's gpt-6-luna, the relay given a
// Decisions URL, is asked at that URL's /decisions (OpenAIDecider), as
// /v1/decisions is, not through the relay's chat.
func TestDecisionsURLClassifier(t *testing.T) {
	s, up, relay := openaiClassified(t, "relay/gpt-6-luna", provider.Rule{Use: "b/big", Intent: "debugging"})
	own := &openaiUp{yes: 0.1, choice: "debugging", score: 2.2}
	ou := httptest.NewServer(http.StripPrefix("/dec", own))
	t.Cleanup(ou.Close)
	withDecisions(t, "relay", ou.URL+"/dec/v1")
	if _, err := s.askClassifier("relay/gpt-6-luna", []string{"feature", "bug"}, before{}, false, "fix this"); err != nil {
		t.Fatal(err)
	}
	hits, _ := own.got()
	rhits, _ := relay.got()
	uhits, _ := up.got()
	if len(hits) == 0 || slices.ContainsFunc(hits, func(h string) bool { return !strings.HasSuffix(strings.Fields(h)[0], "/v1/decisions") }) || len(rhits) != 0 || len(uhits) != 0 {
		t.Fatalf("Decisions URL asked %q, the relay's chat %q, OpenAI %q", hits, rhits, uhits)
	}
}
