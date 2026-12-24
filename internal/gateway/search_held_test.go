package gateway

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// agy-cli and agy-tui hand their model's parallel searches on one a round,
// holding the rest of the batch (#7264, #11256). Their rounds are searches:
// a research turn's second batch is searched, not answered with the note,
// and a turn that spends them all gets its answer from what they found,
// never a completed turn with no text. Another provider keeps searchRounds
// and the note.
// Ported from mingyangtech666's TestAGYSearchBudgetCompletesPendingRound.
func TestHeldSearchRoundsAnswerFromWhatWasFound(t *testing.T) {
	const forever = 1 << 20
	for _, tc := range []struct {
		name   string
		plugin string
		asks   int    // rounds whose reply asks for a search
		client []Tool // the client's own tools
	}{
		{name: "two batches of six", plugin: "agy-cli", asks: 12},
		{name: "spent", plugin: "agy-cli", asks: heldSearchRounds},
		{name: "spent, client tool of the same name", plugin: "agy-cli", asks: heldSearchRounds, client: []Tool{{Name: "web_search"}}},
		{name: "spent, asks once more", plugin: "agy-cli", asks: heldSearchRounds + 1},
		{name: "spent, keeps asking", plugin: "agy-cli", asks: forever},
		{name: "agy-tui, two batches of six", plugin: "agy-tui", asks: 12},
		{name: "agy-tui, spent", plugin: "agy-tui", asks: heldSearchRounds},
		{name: "agy-tui, spent, client tool of the same name", plugin: "agy-tui", asks: heldSearchRounds, client: []Tool{{Name: "web_search"}}},
		{name: "agy-tui, spent, asks once more", plugin: "agy-tui", asks: heldSearchRounds + 1},
		{name: "agy-tui, spent, keeps asking", plugin: "agy-tui", asks: forever},
		{name: "another plugin, two batches of six", plugin: "other", asks: 12},
		{name: "another plugin, spent", plugin: "other", asks: searchRounds},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fresh(t)
			api := newSearchAPIs(t)
			if err := provider.SetSearchAPI(api.api("tavily", "tvly-k")); err != nil {
				t.Fatal(err)
			}
			held := tc.plugin == "agy-cli" || tc.plugin == "agy-tui"
			limit := searchRounds
			if !held {
				if oneCallARound(provider.PluginForTest("local-test", tc.plugin)) {
					t.Fatal("another plugin is held")
				}
			} else {
				limit = heldSearchRounds
			}
			const system = "Keep the answer concise."
			const user = "Research the Go releases"
			const answer = "Go 1.27.1 is the latest release (https://go.dev/dl/)."
			tool := searchTool(tc.client).Name
			id := func(n int) string { return fmt.Sprintf("toolu_%024x", n) }
			cut := held && tc.asks >= limit // the round after the last search has no search tool
			n := 0
			ask := func(_ context.Context, req *Request) (<-chan Event, int, string) {
				n++
				// as the plugin is sent it
				sent, err := parse(provider.Anthropic, anthropicBody(req, "neon", "", false))
				if err != nil {
					t.Errorf("round %d: %v", n, err)
					return nil, 500, "bad test request"
				}
				offered := func(name string) bool {
					return sent.ToolChoice != "none" && slices.ContainsFunc(sent.Tools, func(t Tool) bool { return t.Name == name })
				}
				after := cut && n > limit
				if offered(tool) == after || len(tc.client) > 0 && !offered(tc.client[0].Name) {
					t.Errorf("round %d: tools %+v, choice %q", n, sent.Tools, sent.ToolChoice)
				}
				wantSystem := system
				if after {
					wantSystem = withLine(system, searchSpentLine)
				}
				if sent.System != wantSystem {
					t.Errorf("round %d: system %q, want %q", n, sent.System, wantSystem)
				}
				if after && n == limit+1 {
					// the plugin starts a session with every search beside
					// its result
					if len(sent.Messages) != 1+2*limit || sent.Messages[0].Parts[0].Text != user {
						t.Errorf("round %d lost the request or a search: %d messages", n, len(sent.Messages))
					}
					for i := 1; i <= limit && 2*i < len(sent.Messages); i++ {
						call, result := sent.Messages[2*i-1].Parts[0], sent.Messages[2*i].Parts[0]
						if call.Kind != ToolCall || call.ID != id(i) || !strings.Contains(string(call.Args), fmt.Sprintf("Go release %d", i)) ||
							result.Kind != ToolResult || result.CallID != call.ID || result.IsError || !strings.Contains(result.Text, "go1.27.1") {
							t.Errorf("search %d: %+v %+v", i, call, result)
						}
					}
					if last := sent.Messages[len(sent.Messages)-1].Parts[0]; !strings.HasSuffix(last.Text, searchLimitNote) {
						t.Errorf("the last search's result has no note: %q", last.Text)
					}
				}
				if n > 1 {
					result := sent.Messages[len(sent.Messages)-1].Parts[0]
					if real := n-1 <= limit; result.CallID != id(n-1) || result.IsError == real || real && !strings.Contains(result.Text, "go1.27.1") {
						t.Errorf("round %d: the result of round %d is %+v", n, n-1, result)
					}
				}
				out := make(chan Event, 4)
				out <- Event{Kind: KStart, MsgID: id(n)}
				switch {
				case n <= tc.asks:
					out <- Event{Kind: KToolStart, ID: id(n), Name: tool}
					out <- Event{Kind: KToolArgs, Text: fmt.Sprintf(`{"query":"Go release %d"}`, n)}
					out <- Event{Kind: KStop, Stop: "tool"}
				case len(tc.client) > 0:
					out <- Event{Kind: KToolStart, ID: id(n), Name: tc.client[0].Name}
					out <- Event{Kind: KToolArgs, Text: `{"query":"the client's own"}`}
					out <- Event{Kind: KStop, Stop: "tool"}
				default:
					out <- Event{Kind: KText, Text: answer}
					out <- Event{Kind: KStop, Stop: "stop"}
				}
				close(out)
				return out, 200, ""
			}
			req := &Request{Model: "local-test/neon", System: system, Stream: true, WebSearch: true, Tools: tc.client,
				Messages: []Message{{Role: "user", Parts: []Part{{Kind: Text, Text: user}}}}}
			rec := httptest.NewRecorder()
			New().searchReply(rec, httptest.NewRequest(http.MethodPost, "/v1/responses", nil),
				provider.Responses, provider.PluginForTest("local-test", tc.plugin), req, &Usage{}, ask, true)
			if want := min(tc.asks+1, limit+2); rec.Code != 200 || n != want {
				t.Fatalf("status %d after %d rounds, want %d: %s", rec.Code, n, want, rec.Body)
			}
			var completed, failed bool
			searches := 0
			for _, ev := range events(rec.Body.String()) {
				switch ev["type"] {
				case "response.web_search_call.completed":
					searches++
				case "response.completed":
					completed = true
				case "response.failed":
					failed = true
				}
			}
			if want := min(tc.asks, limit); searches != want {
				t.Errorf("%d searches, want %d", searches, want)
			}
			var calls []map[string]any
			for _, item := range replyItems(t, rec.Body.Bytes(), true) {
				if item["type"] == "function_call" {
					calls = append(calls, item)
				}
			}
			body := rec.Body.String()
			switch {
			case len(tc.client) > 0:
				if !completed || failed || len(calls) != 1 || calls[0]["name"] != tc.client[0].Name {
					t.Fatalf("the client's call didn't reach it: %s", body)
				}
			case tc.asks >= limit+2 && held:
				if !failed || completed || !strings.Contains(body, "spent") {
					t.Fatalf("a model that keeps asking should end in an error: %s", body)
				}
			case tc.asks >= limit+2:
				// as before: the reply ends
				if !completed || failed || strings.Contains(body, answer) {
					t.Fatalf("%s", body)
				}
			default:
				if !completed || failed || !strings.Contains(body, "Go 1.27.1 is the latest release") || len(calls) > 0 {
					t.Fatalf("no answer: %s", body)
				}
			}
		})
	}
}
