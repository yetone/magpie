package gateway

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/budget"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// fetchCardScript is a Claude Code that, asked "fetch-page", reads
// $TEST_FETCH_URL with magpie's web_fetch and says "Fetched answer ok."
// ("fetch-piece": its piece at offset 2000, 1000 characters long);
// asked "fetch-bad", asks web_fetch for a URL it doesn't take; asked
// anything else, says "follow-ok". Every line it is sent is kept in
// $TEST_STDIN_FILE, and each start leaves a file in $TEST_STARTS_DIR.
const fetchCardScript = `#!/bin/sh
if [ "$1" = auth ]; then echo '{"loggedIn":true,"authMethod":"claude.ai","apiProvider":"firstParty","email":"sf@example.com","subscriptionType":"max"}'; exit 0; fi
cb=$(cat "$(printf '%s\n' "$@" | grep -o '"claude-mcp-helper","[^"]*"' | head -1 | sed 's/.*","//; s/"$//')")
touch "$TEST_STARTS_DIR/$$"
fetch() {
  echo '{"type":"stream_event","event":{"type":"message_start","message":{"id":"m1","model":"claude-sonnet-5","usage":{"input_tokens":1}}}}'
  echo '{"type":"stream_event","event":{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"toolu_wf1","name":"mcp__tools__web_fetch"}}}'
  echo '{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{\"url\":\"'"$1"'\"}"}}}'
  echo '{"type":"stream_event","event":{"type":"content_block_stop","index":0}}'
  res=$(curl --noproxy '*' -s -X POST -H 'Content-Type: application/json' --data '{"tool_call_id":"toolu_wf1","name":"web_fetch","arguments":{"url":"'"$1"'"'"$2"'}}' "$cb")
  printf '%s' "$res" > "$TEST_FETCH_RES_FILE"
  say "Fetched answer ok."
}
say() {
  echo '{"type":"stream_event","event":{"type":"content_block_start","index":1,"content_block":{"type":"text","text":""}}}'
  echo '{"type":"stream_event","event":{"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"'"$1"'"}}}'
  echo '{"type":"stream_event","event":{"type":"content_block_stop","index":1}}'
  echo '{"type":"stream_event","event":{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":5}}}'
  echo '{"type":"stream_event","event":{"type":"message_stop"}}'
  echo '{"type":"result","subtype":"success","is_error":false,"result":""}'
}
while IFS= read -r line; do
  case "$line" in
    *control_request*) continue ;;
  esac
  printf '%s\n' "$line" >> "$TEST_STDIN_FILE"
  case "$line" in
    *fetch-page*) fetch "$TEST_FETCH_URL" ;;
    *fetch-bad*) fetch "ftp://files.example/x" ;;
    *fetch-piece*) fetch "$TEST_FETCH_URL" ',"offset":2000,"max_chars":1000' ;;
    *)
      echo '{"type":"stream_event","event":{"type":"message_start","message":{"id":"m2","model":"claude-sonnet-5","usage":{"input_tokens":1}}}}'
      say "follow-ok"
      ;;
  esac
done
`

type fetchCardRig struct {
	srv                         *httptest.Server
	stdin, res, starts, pageURL string
}

func startFetchCardRig(t *testing.T, searchFetch bool) *fetchCardRig {
	t.Helper()
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, "<html><head><title>Go 1.24</title></head><body><p>"+
			strings.Repeat("Go 1.24 released February 2025. ", 200)+"PAGE_TAIL_MARKER</p></body></html>")
	}))
	t.Cleanup(page.Close)
	_, srv, dir := startFakeClaudeBridge(t, fetchCardScript)
	rig := &fetchCardRig{srv: srv, stdin: filepath.Join(dir, "stdin.txt"), res: filepath.Join(dir, "res.json"),
		starts: filepath.Join(dir, "starts"), pageURL: "http://public.example/go124"}
	if err := os.MkdirAll(rig.starts, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TEST_STDIN_FILE", rig.stdin)
	t.Setenv("TEST_FETCH_RES_FILE", rig.res)
	t.Setenv("TEST_STARTS_DIR", rig.starts)
	t.Setenv("TEST_FETCH_URL", rig.pageURL)
	resolveTo(t, map[string]string{"public.example": "93.184.216.34"})
	_ = tun(t, page)
	st := settings.Load()
	st.SearchFetch = searchFetch
	if err := settings.Save(st); err != nil {
		t.Fatal(err)
	}
	return rig
}

func (rig *fetchCardRig) post(t *testing.T, path, body string) string {
	t.Helper()
	_ = os.Remove(rig.res)
	res, err := http.Post(rig.srv.URL+path, "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if res.StatusCode != 200 {
		t.Fatalf("%s: %d %s", path, res.StatusCode, b)
	}
	return string(b)
}

// fetched is the MCP result the fake Claude Code got for its web_fetch.
func (rig *fetchCardRig) fetched(t *testing.T) mcpToolResult {
	t.Helper()
	raw, err := os.ReadFile(rig.res)
	if err != nil {
		t.Fatalf("the web_fetch never ran: %v", err)
	}
	var mr mcpToolResult
	if err := json.Unmarshal(raw, &mr); err != nil {
		t.Fatalf("bad MCP result %q: %v", raw, err)
	}
	return mr
}

func (rig *fetchCardRig) startCount() int {
	entries, _ := os.ReadDir(rig.starts)
	return len(entries)
}

const fetchCardAsk = `{"model":"claude/claude-sonnet-5","max_tokens":100,"stream":false,"tools":[{"type":"web_search_20250305","name":"web_search"}],"messages":[{"role":"user","content":"fetch-page"}]}`

// An Anthropic client of a Claude subscription's search turn is shown the
// page magpie's web_fetch read as Anthropic's own web_fetch shows one: a
// server_tool_use named web_fetch with its URL, then a
// web_fetch_tool_result with the page's URL, title and the start of its
// text, never the page (ab18x on Discord). Sent back in the next turn's
// history, the card is nothing to the subscription: the same Claude Code
// run goes on, and it is never handed the card.
func TestClaudeSearchFetchShowsAnthropicClientTheCard(t *testing.T) {
	rig := startFetchCardRig(t, true)

	whole := rig.post(t, "/v1/messages", fetchCardAsk)
	if mr := rig.fetched(t); mr.IsError {
		t.Fatalf("the fetch failed: %+v", mr)
	}
	var reply struct {
		Content []json.RawMessage `json:"content"`
	}
	if err := json.Unmarshal([]byte(whole), &reply); err != nil {
		t.Fatalf("%v: %s", err, whole)
	}
	var types []string
	for _, b := range reply.Content {
		types = append(types, gjsonType(b))
	}
	if strings.Join(types, ",") != "server_tool_use,web_fetch_tool_result,text" {
		t.Fatalf("the reply's blocks are %v, want the web_fetch card then the text: %s", types, whole)
	}
	var call struct {
		ID, Name string
		Input    map[string]string
	}
	_ = json.Unmarshal(reply.Content[0], &call)
	if call.Name != "web_fetch" || call.Input["url"] != rig.pageURL || !strings.HasPrefix(call.ID, "srvtoolu_") {
		t.Fatalf("the card's call is %+v: %s", call, reply.Content[0])
	}
	var result struct {
		ToolUseID string `json:"tool_use_id"`
		Content   struct {
			Type    string `json:"type"`
			URL     string `json:"url"`
			Content struct {
				Type   string `json:"type"`
				Title  string `json:"title"`
				Source struct {
					Type, MediaType, Data string
				} `json:"source"`
			} `json:"content"`
			RetrievedAt string `json:"retrieved_at"`
		} `json:"content"`
	}
	_ = json.Unmarshal(reply.Content[1], &result)
	c := result.Content
	if result.ToolUseID != call.ID || c.Type != "web_fetch_result" || c.URL != rig.pageURL || c.Content.Type != "document" ||
		c.Content.Title != "Go 1.24" || c.Content.Source.Type != "text" || !strings.HasPrefix(c.Content.Source.Data, "Go 1.24 released February 2025.") || c.RetrievedAt == "" {
		t.Fatalf("the card's result is %+v: %s", result, reply.Content[1])
	}
	if n := utf8.RuneCountInString(c.Content.Source.Data); n > fetchCardChars+1 {
		t.Errorf("the card carries %d characters of the page, more than %d", n, fetchCardChars+1)
	}
	if strings.Contains(whole, "PAGE_TAIL_MARKER") || strings.Contains(whole, `"tool_use"`) || strings.Contains(whole, "mcp__tools") || strings.Contains(whole, "mcp__magpie") {
		t.Fatalf("the client was given the page whole, or magpie's own call: %s", whole)
	}

	// the next turn carries the card back: the same run goes on, and is
	// told only the new message
	starts := rig.startCount()
	before, _ := os.ReadFile(rig.stdin)
	history, _ := json.Marshal(reply.Content)
	next := `{"model":"claude/claude-sonnet-5","max_tokens":100,"stream":false,"tools":[{"type":"web_search_20250305","name":"web_search"}],"messages":[{"role":"user","content":"fetch-page"},{"role":"assistant","content":` +
		string(history) + `},{"role":"user","content":"and then?"}]}`
	if got := rig.post(t, "/v1/messages", next); !strings.Contains(got, "follow-ok") {
		t.Fatalf("the turn after the card: %s", got)
	}
	if rig.startCount() != starts {
		t.Errorf("the card in the history started Claude Code again (%d starts, was %d)", rig.startCount(), starts)
	}
	after, _ := os.ReadFile(rig.stdin)
	told := after[len(before):]
	if !bytes.Contains(told, []byte("and then?")) || bytes.Contains(told, []byte("web_fetch")) || bytes.Contains(told, []byte(fetchCardMark)) {
		t.Errorf("Claude Code was told %s", told)
	}
}

func gjsonType(b []byte) string {
	var v struct{ Type string }
	_ = json.Unmarshal(b, &v)
	return v.Type
}

// Streamed, the card is two blocks of their own at the next indexes, each
// started and stopped, the call's URL in its input_json_delta, as
// Anthropic's own web_fetch streams.
func TestClaudeSearchFetchCardStreams(t *testing.T) {
	rig := startFetchCardRig(t, true)
	stream := rig.post(t, "/v1/messages", strings.Replace(fetchCardAsk, `"stream":false`, `"stream":true`, 1))
	type ev struct {
		Type         string `json:"type"`
		Index        int    `json:"index"`
		ContentBlock struct {
			Type, Name string
			Content    struct{ Type, URL string }
		} `json:"content_block"`
		Delta struct {
			Type        string
			PartialJSON string `json:"partial_json"`
		} `json:"delta"`
	}
	var starts []ev
	open := map[int]bool{}
	deltas := map[int]string{}
	sc := bufio.NewScanner(strings.NewReader(stream))
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		line, ok := strings.CutPrefix(sc.Text(), "data: ")
		if !ok {
			continue
		}
		var e ev
		if json.Unmarshal([]byte(line), &e) != nil {
			continue
		}
		switch e.Type {
		case "content_block_start":
			if len(open) > 0 {
				t.Fatalf("block %d started while %v was open: %s", e.Index, open, stream)
			}
			if e.Index != len(starts) {
				t.Fatalf("block %d started after %d blocks: %s", e.Index, len(starts), stream)
			}
			open[e.Index] = true
			starts = append(starts, e)
		case "content_block_delta":
			if !open[e.Index] {
				t.Fatalf("a delta of block %d, which isn't open: %s", e.Index, stream)
			}
			deltas[e.Index] += e.Delta.PartialJSON
		case "content_block_stop":
			if !open[e.Index] {
				t.Fatalf("block %d stopped, which isn't open: %s", e.Index, stream)
			}
			delete(open, e.Index)
		}
	}
	if len(starts) != 3 || starts[0].ContentBlock.Type != "server_tool_use" || starts[0].ContentBlock.Name != "web_fetch" ||
		starts[1].ContentBlock.Type != "web_fetch_tool_result" || starts[1].ContentBlock.Content.Type != "web_fetch_result" ||
		starts[1].ContentBlock.Content.URL != rig.pageURL || starts[2].ContentBlock.Type != "text" {
		t.Fatalf("the streamed blocks are %+v: %s", starts, stream)
	}
	if deltas[0] != `{"url":"`+rig.pageURL+`"}` {
		t.Errorf("the call's input streamed as %q", deltas[0])
	}
	if strings.Contains(stream, "PAGE_TAIL_MARKER") {
		t.Errorf("the page was streamed whole: %s", stream)
	}
}

// A page read in pieces shows each piece's card with the offset and
// max_chars that picked it, whole and streamed, so the cards of one long
// page aren't one fetch shown again and again (ab18x on Discord).
func TestClaudeSearchFetchCardShowsThePiece(t *testing.T) {
	rig := startFetchCardRig(t, true)
	ask := strings.Replace(fetchCardAsk, "fetch-page", "fetch-piece", 1)
	want := `{"url":"` + rig.pageURL + `","offset":2000,"max_chars":1000}`

	whole := rig.post(t, "/v1/messages", ask)
	if mr := rig.fetched(t); mr.IsError {
		t.Fatalf("the fetch failed: %+v", mr)
	}
	if !strings.Contains(whole, `"input":`+want) {
		t.Errorf("the card's input isn't %s: %s", want, whole)
	}
	stream := rig.post(t, "/v1/messages", strings.Replace(ask, `"stream":false`, `"stream":true`, 1))
	delta, _ := json.Marshal(want)
	if !strings.Contains(stream, `"partial_json":`+string(delta)) {
		t.Errorf("the streamed card's input isn't %s: %s", want, stream)
	}

	// a whole page's card is its URL alone, as before
	plain := rig.post(t, "/v1/messages", fetchCardAsk)
	if !strings.Contains(plain, `"input":{"url":"`+rig.pageURL+`"}`) {
		t.Errorf("a whole page's card: %s", plain)
	}
}

// A fetch that fails is shown as Anthropic's web_fetch shows one, with an
// error_code and nothing of why.
func TestClaudeSearchFetchCardOfAFailedFetch(t *testing.T) {
	rig := startFetchCardRig(t, true)
	whole := rig.post(t, "/v1/messages", strings.Replace(fetchCardAsk, "fetch-page", "fetch-bad", 1))
	if mr := rig.fetched(t); !mr.IsError {
		t.Fatalf("an ftp:// URL was fetched: %+v", mr)
	}
	if !strings.Contains(whole, `"content":{"error_code":"invalid_tool_input","type":"web_fetch_tool_result_error"}`) ||
		!strings.Contains(whole, `"input":{"url":"ftp://files.example/x"}`) {
		t.Fatalf("no error card: %s", whole)
	}
	for _, c := range []struct {
		asked string
		err   error
		want  string
	}{
		{"http://public.example/x", errors.New("couldn't fetch"), "url_not_accessible"},
		{"file:///etc/passwd", errors.New("web_fetch reads only http"), "invalid_tool_input"},
		{"http://public.example/x", &budget.Refusal{}, "unavailable"},
	} {
		if got := fetchCardEvent(fetchArgs{URL: c.asked}, "", c.err).Code; got != c.want {
			t.Errorf("%s, %v: error_code %q, want %q", c.asked, c.err, got, c.want)
		}
	}
}

// A Chat or Responses client is shown nothing of the fetch, as before:
// the card is Anthropic's alone.
func TestClaudeSearchFetchCardOnlyToAnthropicClients(t *testing.T) {
	rig := startFetchCardRig(t, true)
	for path, ask := range map[string]string{
		"/v1/chat/completions": `{"model":"claude/claude-sonnet-5","stream":false,"web_search_options":{},"messages":[{"role":"user","content":"fetch-page"}]}`,
		"/v1/responses":        `{"model":"claude/claude-sonnet-5","stream":false,"tools":[{"type":"web_search"}],"input":"fetch-page"}`,
	} {
		got := rig.post(t, path, ask)
		if mr := rig.fetched(t); mr.IsError {
			t.Fatalf("%s: the fetch failed: %+v", path, mr)
		}
		if !strings.Contains(got, "Fetched answer ok.") || strings.Contains(got, "web_fetch") || strings.Contains(got, fetchCardMark) {
			t.Errorf("%s: %s", path, got)
		}
	}
}

// fetchCardHistory is a Claude Code turn after one the card was shown in,
// with a web_fetch Anthropic's own server ran beside it.
const fetchCardHistory = `{"model":"%MODEL%","max_tokens":100,"stream":false,"tools":[{"type":"web_fetch_20250910","name":"web_fetch"}],"messages":[
	{"role":"user","content":"read go.dev"},
	{"role":"assistant","content":[
		{"type":"server_tool_use","id":"srvtoolu_magpiefetch_18a0b1c2d3e4f5a600000001","name":"web_fetch","input":{"url":"https://go.dev/doc/go1.24"}},
		{"type":"web_fetch_tool_result","tool_use_id":"srvtoolu_magpiefetch_18a0b1c2d3e4f5a600000001","content":{"type":"web_fetch_result","url":"https://go.dev/doc/go1.24","content":{"type":"document","source":{"type":"text","media_type":"text/plain","data":"MAGPIE_CARD_TEXT"},"title":"Go 1.24"},"retrieved_at":"2026-12-09T00:00:00Z"}},
		{"type":"server_tool_use","id":"srvtoolu_01ANTHROPICOWN","name":"web_fetch","input":{"url":"https://go.dev/dl/"}},
		{"type":"web_fetch_tool_result","tool_use_id":"srvtoolu_01ANTHROPICOWN","content":{"type":"web_fetch_result","url":"https://go.dev/dl/","content":{"type":"document","source":{"type":"text","media_type":"text/plain","data":"ANTHROPIC_FETCHED"}},"retrieved_at":"2026-12-09T00:00:00Z"}},
		{"type":"text","text":"Go 1.24 came out in February."}]},
	{"role":"assistant","content":[
		{"type":"server_tool_use","id":"srvtoolu_magpiefetch_18a0b1c2d3e4f5a600000002","name":"web_fetch","input":{"url":"ftp://x"}},
		{"type":"web_fetch_tool_result","tool_use_id":"srvtoolu_magpiefetch_18a0b1c2d3e4f5a600000002","content":{"type":"web_fetch_tool_result_error","error_code":"invalid_tool_input"}}]},
	{"role":"user","content":"and Go 1.25?"}]}`

// The cards come out of a Messages request relayed as the client wrote it,
// and nothing else does: Anthropic's own web_fetch, the text, the other
// messages. A request with none comes back byte for byte.
func TestOwnCardsOut(t *testing.T) {
	got := ownCardsOut([]byte(fetchCardHistory))
	if !json.Valid(got) {
		t.Fatalf("not JSON: %s", got)
	}
	if bytes.Contains(got, []byte(fetchCardMark)) || bytes.Contains(got, []byte("MAGPIE_CARD_TEXT")) {
		t.Errorf("a card is still in the request: %s", got)
	}
	for _, kept := range []string{"srvtoolu_01ANTHROPICOWN", "ANTHROPIC_FETCHED", "Go 1.24 came out in February.", "read go.dev", "and Go 1.25?", "web_fetch_20250910"} {
		if !bytes.Contains(got, []byte(kept)) {
			t.Errorf("%q was lost: %s", kept, got)
		}
	}
	var msgs struct{ Messages []json.RawMessage }
	_ = json.Unmarshal(got, &msgs)
	if len(msgs.Messages) != 3 {
		t.Errorf("an assistant message of cards alone should go, leaving 3: %s", got)
	}
	none := []byte(strings.ReplaceAll(fetchCardHistory, fetchCardMark, "srvtoolu_01OTHER_"))
	if again := ownCardsOut(none); !bytes.Equal(again, none) {
		t.Errorf("a request with no card changed: %s", again)
	}
}

// fetchCardVendor answers every API with a word of text, keeping each
// request it was sent.
type fetchCardVendor struct {
	proto provider.Protocol
	mu    sync.Mutex
	got   []byte
}

func (v *fetchCardVendor) last() []byte {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.got
}

func (v *fetchCardVendor) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	v.mu.Lock()
	v.got = b
	v.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	switch v.proto {
	case provider.Responses:
		io.WriteString(w, `{"id":"r1","object":"response","status":"completed","model":"m","output":[{"type":"message","id":"msg1","role":"assistant","content":[{"type":"output_text","text":"vendor-ok"}]}],"usage":{"input_tokens":5,"output_tokens":5}}`)
	case provider.Chat:
		io.WriteString(w, `{"id":"c1","object":"chat.completion","model":"m","choices":[{"index":0,"message":{"role":"assistant","content":"vendor-ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":5,"completion_tokens":5}}`)
	default:
		io.WriteString(w, `{"id":"m1","type":"message","role":"assistant","model":"m","content":[{"type":"text","text":"vendor-ok"}],"stop_reason":"end_turn","usage":{"input_tokens":5,"output_tokens":5}}`)
	}
}

// The history that carries the cards back reaches every upstream without
// them: a Messages one given the client's body as it came (an Anthropic API
// key, a relay) keeps Anthropic's own web_fetch and loses only magpie's;
// a translated one is given neither, as magpie's web_search card isn't.
// So with the cards Kelivo sends back as its own calls (kelivoCardHistory):
// every upstream loses them and keeps the rest.
func TestFetchCardsNeverReachAnUpstream(t *testing.T) {
	cases := []struct {
		name, history           string
		gone, kept, keptByAsked []string
	}{
		{"cards", fetchCardHistory, []string{fetchCardMark, "MAGPIE_CARD_TEXT"},
			[]string{"Go 1.24 came out in February.", "and Go 1.25?", "read go.dev"}, []string{"srvtoolu_01ANTHROPICOWN"}},
		{"kelivo", kelivoCardHistory, kelivoGone, kelivoKept, nil},
	}
	for _, upAPI := range []provider.Protocol{provider.Anthropic, provider.Chat, provider.Responses} {
		for _, c := range cases {
			t.Run(string(upAPI)+"/"+c.name, func(t *testing.T) {
				fresh(t)
				up := &fetchCardVendor{proto: upAPI}
				vendor := httptest.NewServer(up)
				t.Cleanup(vendor.Close)
				p := provider.Provider{ID: "fc", Name: "FC", Key: "k", Models: []string{"m"}}
				switch upAPI {
				case provider.Responses:
					p.Responses = vendor.URL + "/v1"
				case provider.Chat:
					p.Chat = vendor.URL + "/v1"
				default:
					p.Anthropic = vendor.URL
				}
				if err := provider.Save(p); err != nil {
					t.Fatal(err)
				}
				srv := httptest.NewServer(New().Handler())
				t.Cleanup(srv.Close)
				ask := strings.Replace(c.history, "%MODEL%", "fc/m", 1)
				for _, path := range []string{"/v1/messages", "/v1/messages/count_tokens"} {
					if upAPI != provider.Anthropic && path != "/v1/messages" {
						continue
					}
					res, err := http.Post(srv.URL+path, "application/json", strings.NewReader(ask))
					if err != nil {
						t.Fatal(err)
					}
					reply, _ := io.ReadAll(res.Body)
					res.Body.Close()
					if res.StatusCode != 200 {
						t.Fatalf("%s: %d %s", path, res.StatusCode, reply)
					}
					sent := up.last()
					if len(sent) == 0 {
						t.Fatalf("%s: nothing reached the upstream", path)
					}
					for _, gone := range c.gone {
						if bytes.Contains(sent, []byte(gone)) {
							t.Errorf("%s: magpie's card (%q) reached the upstream: %s", path, gone, sent)
						}
					}
					for _, kept := range c.kept {
						if !bytes.Contains(sent, []byte(kept)) {
							t.Errorf("%s: %q was lost: %s", path, kept, sent)
						}
					}
					for _, kept := range c.keptByAsked {
						if upAPI == provider.Anthropic && !bytes.Contains(sent, []byte(kept)) {
							t.Errorf("%s: Anthropic's own %q was taken out: %s", path, kept, sent)
						}
					}
					if path == "/v1/messages" && !bytes.Contains(reply, []byte("vendor-ok")) {
						t.Errorf("%s: %s", path, reply)
					}
				}
			})
		}
	}
}
