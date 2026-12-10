package gateway

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// A card a client's protocol has no place for (a web_fetch's to a Chat
// or Responses client, a search's to a Chat one) is none of the answer:
// a 429 after it, before anything the client is shown, is still a 429,
// so the agent or another account takes over. A card the client is shown
// starts the stream as before, and so does a keepalive (#9586, ManTouMT's
// test, with the search card added).
func TestUnshownCardStartsNoStream(t *testing.T) {
	fetch := fetchCardEvent(fetchArgs{URL: "https://example.test/docs"}, "", errors.New("unavailable"))
	search := Event{Kind: KSearch, Text: "magpie", Hits: []Hit{{Title: "magpie", URL: "https://example.test/magpie"}}}
	limited := Event{Kind: KError, Status: 429, Text: "rate limited"}
	start := Event{Kind: KStart, Model: "fixture"}
	for _, tc := range []struct {
		name   string
		proto  provider.Protocol
		events []Event
		want   int
		body   string
	}{
		{"chat/429", provider.Chat, []Event{start, limited}, 429, ""},
		{"chat/fetch then 429", provider.Chat, []Event{start, fetch, limited}, 429, ""},
		{"responses/fetch then 429", provider.Responses, []Event{start, fetch, limited}, 429, ""},
		{"gemini/fetch then 429", provider.Gemini, []Event{start, fetch, limited}, 429, ""},
		{"chat/search then 429", provider.Chat, []Event{start, search, limited}, 429, ""},
		{"chat/search and fetch then 429", provider.Chat, []Event{start, search, fetch, limited}, 429, ""},
		{"messages/fetch then 429", provider.Anthropic, []Event{start, fetch, limited}, 200, "web_fetch_tool_result"},
		{"responses/search then 429", provider.Responses, []Event{start, search, limited}, 200, "web_search_call"},
		{"chat/fetch then text", provider.Chat, []Event{start, fetch, {Kind: KText, Text: "hello"}, {Kind: KStop, Stop: "stop"}}, 200, "hello"},
		{"chat/fetch, keepalive, then 429", provider.Chat, []Event{start, fetch, {Kind: KAlive}, limited}, 200, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				ch := make(chan Event, len(tc.events))
				for _, ev := range tc.events {
					ch <- ev
				}
				close(ch)
				var u Usage
				relayFailing(w, r, tc.proto, "Claude Code", &Request{Model: "fixture", Stream: true}, ch, &u,
					func(int, string) {}, nil, func(string, string, bool) {})
			}))
			defer server.Close()
			resp, err := server.Client().Get(server.URL)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			raw, err := io.ReadAll(resp.Body)
			if err != nil {
				t.Fatal(err)
			}
			if resp.StatusCode != tc.want {
				t.Errorf("status = %d, want %d (body: %s)", resp.StatusCode, tc.want, raw)
			}
			if tc.body != "" && !strings.Contains(string(raw), tc.body) {
				t.Errorf("body missing %q: %s", tc.body, raw)
			}
		})
	}
}

// shownTo says of each card what each protocol's encoder does with it:
// a card that draws nothing holds no stream back once an encoder learns
// to draw it, and one said to be shown never starts a stream of nothing.
func TestShownToIsWhatEncodersDraw(t *testing.T) {
	cards := []Event{
		{Kind: KSearch, Text: "magpie", Hits: []Hit{{Title: "magpie", URL: "https://example.test/magpie"}}},
		fetchCardEvent(fetchArgs{URL: "https://example.test/docs"}, "the page", nil),
		{Kind: KAdvice, ID: "srvtoolu_advice", Text: "check the tests first"},
		{Kind: KImage, Name: "image/png", Text: "iVBORw0KGgo="},
		// a block an upstream's server tool wrote, kept for its next
		// round (#9689): drawn by none
		{Kind: KServerBlock, Name: sealAnthropic, Text: `{"type":"web_search_tool_result","tool_use_id":"srvtoolu_1","content":[]}`},
	}
	for _, proto := range []provider.Protocol{provider.Anthropic, provider.Chat, provider.Responses, provider.Gemini, provider.CodeAssist} {
		for _, ev := range cards {
			rec := httptest.NewRecorder()
			enc := encoder(proto, newSSEWriter(rec), &Request{Model: "fixture", Stream: true})
			enc.event(Event{Kind: KStart, Model: "fixture"})
			before := rec.Body.Len()
			enc.event(ev)
			if drew := rec.Body.Len() > before; drew != shownTo(proto, ev) {
				t.Errorf("%s, event kind %d: encoder drew %v, shownTo says %v (%q)", proto, ev.Kind, drew, shownTo(proto, ev), rec.Body.String()[before:])
			}
		}
	}
}
