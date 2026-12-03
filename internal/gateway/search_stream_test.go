package gateway

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// streamOnlySearcher answers as #8772's Anthropic-compatible relay does: a
// request with stream:true gets the search's server_tool_use and
// web_search_tool_result blocks, and one without gets the thinking and the
// text alone, its usage still counting the search. With refuse set, a
// request without stream:true is turned away with a 400, as a relay that
// only streams answers; with empty, it is a 200 with no body.
type streamOnlySearcher struct {
	*httptest.Server
	mu      sync.Mutex
	streams []bool // stream:true, for each search asked
	refuse  bool
	empty   bool
}

func newStreamOnlySearcher(t *testing.T) *streamOnlySearcher {
	f := &streamOnlySearcher{}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			io.WriteString(w, `{"data":[{"id":"m1"}]}`)
			return
		}
		var q struct {
			Stream bool `json:"stream"`
		}
		b, _ := io.ReadAll(r.Body)
		json.Unmarshal(b, &q)
		f.mu.Lock()
		f.streams = append(f.streams, q.Stream)
		refuse, empty := f.refuse, f.empty
		f.mu.Unlock()
		if !q.Stream {
			switch {
			case refuse:
				http.Error(w, `{"type":"error","error":{"type":"invalid_request_error","message":"stream must be set to true"}}`, 400)
			case empty:
				w.Header().Set("Content-Type", "application/json")
			default:
				w.Header().Set("Content-Type", "application/json")
				io.WriteString(w, `{"id":"msg_1","type":"message","role":"assistant","model":"m1","content":[
					{"type":"thinking","thinking":"I should search.","signature":"sig"},
					{"type":"text","text":"Go 1.27.1 is the latest release, see https://go.dev/dl/."}],
					"stop_reason":"end_turn","usage":{"input_tokens":120,"output_tokens":40,"server_tool_use":{"web_search_requests":1}}}`)
			}
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, sse(
			`event: message_start`+"\n"+`data: {"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"m1","content":[],"stop_reason":null,"usage":{"input_tokens":120,"output_tokens":1}}}`,
			`event: content_block_start`+"\n"+`data: {"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":"","signature":""}}`,
			`event: content_block_delta`+"\n"+`data: {"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"I should search."}}`,
			`event: content_block_delta`+"\n"+`data: {"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"sig"}}`,
			`event: content_block_stop`+"\n"+`data: {"type":"content_block_stop","index":0}`,
			`event: content_block_start`+"\n"+`data: {"type":"content_block_start","index":1,"content_block":{"type":"server_tool_use","id":"srvtoolu_1","name":"web_search","input":{}}}`,
			`event: content_block_delta`+"\n"+`data: {"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"{\"query\": \"latest go\"}"}}`,
			`event: content_block_stop`+"\n"+`data: {"type":"content_block_stop","index":1}`,
			`event: content_block_start`+"\n"+`data: {"type":"content_block_start","index":2,"content_block":{"type":"web_search_tool_result","tool_use_id":"srvtoolu_1","content":[{"type":"web_search_result","title":"All releases - The Go Programming Language","url":"https://go.dev/dl/","encrypted_content":"SEALED","page_age":"December 1, 2026"}]}}`,
			`event: content_block_stop`+"\n"+`data: {"type":"content_block_stop","index":2}`,
			`event: content_block_start`+"\n"+`data: {"type":"content_block_start","index":3,"content_block":{"type":"text","text":""}}`,
			`event: content_block_delta`+"\n"+`data: {"type":"content_block_delta","index":3,"delta":{"type":"text_delta","text":"Go 1.27.1 is the latest release, see https://go.dev/dl/."}}`,
			`event: content_block_stop`+"\n"+`data: {"type":"content_block_stop","index":3}`,
			`event: message_delta`+"\n"+`data: {"type":"message_delta","delta":{"stop_reason":"end_turn","stop_sequence":null},"usage":{"output_tokens":40,"server_tool_use":{"web_search_requests":1}}}`,
			`event: message_stop`+"\n"+`data: {"type":"message_stop"}`))
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *streamOnlySearcher) asked() []bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]bool(nil), f.streams...)
}

// The searcher's model is asked streamed (#8772): a relay that writes its
// search's blocks only into a stream answered magpie's stream:false with
// the text alone, so the pages it found were lost, and Claude Code's
// WebSearch said "No links found". One that turns stream:false away, or
// answers it with nothing, searches too.
func TestSearcherAskedStreamed(t *testing.T) {
	for _, tc := range []struct {
		name          string
		refuse, empty bool
	}{{"text alone", false, false}, {"refused", true, false}, {"empty", false, true}} {
		t.Run(tc.name, func(t *testing.T) {
			searchSandbox(t)
			f := newStreamOnlySearcher(t)
			f.refuse, f.empty = tc.refuse, tc.empty
			save(t, provider.Provider{ID: "relay", Name: "Relay", Key: "k", Searches: true, Anthropic: f.URL, Models: []string{"m1"}})
			st := settings.Load()
			st.Searcher = "relay/m1"
			if err := settings.Save(st); err != nil {
				t.Fatal(err)
			}

			said, found, err := New().modelSearch(context.Background(), "latest go")
			if err != nil {
				t.Fatalf("search: %v", err)
			}
			if len(found) != 1 || found[0].URL != "https://go.dev/dl/" || found[0].Title != "All releases - The Go Programming Language" || found[0].PageAge != "December 1, 2026" {
				t.Fatalf("found %+v", found)
			}
			if !strings.Contains(said, "Sources:\n- All releases - The Go Programming Language — https://go.dev/dl/") {
				t.Fatalf("said %q", said)
			}
			if strings.Contains(said, "SEALED") {
				t.Fatalf("the relay's encrypted_content went on: %q", said)
			}
			if got := f.asked(); len(got) != 1 || !got[0] {
				t.Fatalf("the relay was asked stream=%v, want one streamed request", got)
			}
		})
	}
}
