package gateway

import (
	"cmp"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/budget"
)

// A page magpie's web_fetch read for the model in a Claude subscription's
// search turn (search_fetch.go, #9030) was told to nobody: the fetch runs
// in the gateway, so a turn that only read pages showed its client no card
// at all (ab18x on Discord). An Anthropic client is told it as Anthropic's
// own web_fetch tells it: a server_tool_use block named web_fetch with the
// URL, then a web_fetch_tool_result with the page read (its title, the URL
// it was read from and the start of its text, not the page) or the
// error_code of a fetch that failed. Every other client is told nothing,
// as before.
//
// The client sends both blocks back in its history. Read into a request
// (readAdvised) they are nothing, as magpie's web_search card is, so the
// Claude subscription and every translated upstream never see them. A
// Messages upstream given the client's body as it came (an Anthropic API
// key, a relay) never offered web_fetch and never ran this call, so both
// blocks are taken out of it first (ownCardsOut). Their ids carry
// fetchCardMark, which none of Anthropic's own srvtoolu_ ids do, so a
// real web_fetch of Anthropic's in the same history goes on as it came.

// fetchCardMark is in the id of every web_fetch card magpie makes.
const fetchCardMark = "srvtoolu_magpiefetch_"

// fetchCardChars is how much of the page's text the card carries: enough
// to show what was read, never the page.
const fetchCardChars = 500

// fetchCardID is a new web_fetch card's id.
func fetchCardID() string { return fetchCardMark + newID() }

// fetchCardEvent is the card of the web_fetch a asked, which answered got
// or failed with err.
func fetchCardEvent(a fetchArgs, got string, err error) Event {
	ev := Event{Kind: KFetch, Text: fetchCardInput(a)}
	if err != nil {
		ev.Code = fetchErrorCode(a.URL, err)
		return ev
	}
	ev.Hits = []Hit{fetchCardHit(a.URL, got)}
	return ev
}

// fetchCardInput is the input a web_fetch card shows, as JSON: the URL,
// and the offset and max_chars that picked the piece read when the model
// gave them, so the cards of a long page read in pieces are told apart
// (ab18x on Discord), not one fetch shown again and again.
func fetchCardInput(a fetchArgs) string {
	in := struct {
		URL      string `json:"url"`
		Offset   int    `json:"offset,omitempty"`
		MaxChars int    `json:"max_chars,omitempty"`
	}{a.URL, a.Offset, a.MaxChars}
	b, _ := json.Marshal(in)
	return string(b)
}

// fetchErrorCode is the error_code of Anthropic's web_fetch nearest to a
// failed fetch: a URL web_fetch doesn't take, the gateway key's limit, or
// a page that couldn't be read.
func fetchErrorCode(asked string, err error) string {
	var refused *budget.Refusal
	if errors.As(err, &refused) {
		return "unavailable"
	}
	u, perr := url.Parse(strings.TrimSpace(asked))
	if perr != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "invalid_tool_input"
	}
	return "url_not_accessible"
}

// fetchCardHit is the page a web_fetch answer (fetchPart's) tells of: the
// URL it was read from, its title, and the start of its text.
func fetchCardHit(asked, got string) Hit {
	h := Hit{URL: strings.TrimSpace(asked)}
	head, text, _ := strings.Cut(got, "\n\n")
	for line := range strings.SplitSeq(head, "\n") {
		switch {
		case strings.HasPrefix(line, "URL: "):
			h.URL = strings.TrimPrefix(line, "URL: ")
		case strings.HasPrefix(line, "Title: "):
			h.Title = strings.TrimPrefix(line, "Title: ")
		}
	}
	// the note of where the rest starts is web_fetch's to the model
	if i := strings.LastIndex(text, "\n\n["); i >= 0 && strings.HasSuffix(text, " to read on]") {
		text = text[:i]
	}
	text = strings.TrimSpace(text)
	if r := []rune(text); len(r) > fetchCardChars {
		text = strings.TrimSpace(string(r[:fetchCardChars])) + "…"
	}
	h.Cited = text
	return h
}

// fetchCallBlock is the server_tool_use block of a web_fetch card: with
// its input (fetchCardInput's JSON) when full, or {} for a stream, which
// tells the input in an input_json_delta after it.
func fetchCallBlock(id, input string, full bool) map[string]any {
	var in any = map[string]any{}
	if full && json.Valid([]byte(input)) {
		in = json.RawMessage(input)
	}
	return map[string]any{"type": "server_tool_use", "id": id, "name": fetchMCPTool, "input": in}
}

// fetchResultBlock is the web_fetch_tool_result block of a web_fetch card:
// the page read, or the error_code of a fetch that failed.
func fetchResultBlock(id string, hits []Hit, code string) map[string]any {
	if code != "" || len(hits) == 0 {
		return map[string]any{"type": "web_fetch_tool_result", "tool_use_id": id,
			"content": map[string]any{"type": "web_fetch_tool_result_error", "error_code": cmp.Or(code, "unavailable")}}
	}
	h := hits[0]
	doc := map[string]any{"type": "document",
		"source": map[string]any{"type": "text", "media_type": "text/plain", "data": h.Cited}}
	if h.Title != "" {
		doc["title"] = h.Title
	}
	return map[string]any{"type": "web_fetch_tool_result", "tool_use_id": id,
		"content": map[string]any{"type": "web_fetch_result", "url": h.URL, "content": doc,
			"retrieved_at": time.Now().UTC().Format(time.RFC3339)}}
}

// srvtoolPrefix begins the id of every server tool call, Anthropic's and
// the cards magpie shows.
const srvtoolPrefix = "srvtoolu_"

// ownCardID says id is one magpie minted for a card it showed an
// Anthropic client: a web_fetch card's (fetchCardMark), or a web_search
// card's, srvtoolu_ and newID's 24 lowercase hex digits (anthropic.go's
// KSearch). Anthropic's own srvtoolu_ ids are base62 ("srvtoolu_01…"),
// so a real web_search or web_fetch of Anthropic's goes on as it came.
func ownCardID(id string) bool {
	if strings.HasPrefix(id, fetchCardMark) {
		return true
	}
	hex, ok := strings.CutPrefix(id, srvtoolPrefix)
	if !ok || len(hex) != 24 {
		return false
	}
	for _, c := range []byte(hex) {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// A client that replays server tool blocks only to Anthropic's own host
// (Kelivo 1.3.9's claude_history.dart, through a relay such as new-api)
// sends a card back as a call of its own: a tool_use with the card's id
// and name, then a user tool_result with the card's content cut to 4000
// characters (ab18x on Discord). Read as the client's own call, it was a
// history no run of the Claude subscription had had, so a new Claude Code
// started from the transcript with only the cut cards, and every
// translated upstream was told a call of a tool it was never offered.
// The pair is nothing, as the card it was is (ownCardCall, readAdvised,
// ownCardsOut). The advisor's call is never one: its ids are srvtoolu_
// too (advisor_serve.go), and it is magpie's tool the model calls.

// ownCardCall says a client tool_use named name with id is a card magpie
// showed, sent back as the client's own call.
func ownCardCall(name, id string) bool {
	return name != advisorTool && ownCardID(id)
}

type srvBlock struct {
	Type      string `json:"type"`
	ID        string `json:"id"`
	Name      string `json:"name"`
	ToolUseID string `json:"tool_use_id"`
}

// dropSrvBlocks removes blocks selected by drop from an Anthropic Messages
// body's messages array, dropping any message left empty. Fast-exits byte for
// byte when body contains no srvtoolu_ prefix or no block matches, leaving
// untouched messages and every other top-level field byte for byte as sent.
func dropSrvBlocks(body []byte, drop func(srvBlock) bool) []byte {
	if !bodyHas(body, srvtoolPrefix) {
		return body
	}
	var msgs []json.RawMessage
	raw, found, ok := topMember(body, "messages")
	if !ok || !found || decodeJSONView(raw, &msgs) != nil {
		return body
	}
	out := make([]json.RawMessage, 0, len(msgs))
	changed := false
	for _, m := range msgs {
		var msg struct {
			Content json.RawMessage `json:"content"`
		}
		var content []json.RawMessage
		if !bodyHas(m, srvtoolPrefix) || decodeJSONView(m, &msg) != nil || decodeJSONView(msg.Content, &content) != nil {
			out = append(out, m)
			continue
		}
		var kept []json.RawMessage
		for _, b := range content {
			var bl srvBlock
			if decodeJSONView(b, &bl) == nil && drop(bl) {
				continue
			}
			kept = append(kept, b)
		}
		if len(kept) == len(content) {
			out = append(out, m)
			continue
		}
		changed = true
		if len(kept) == 0 {
			continue
		}
		encKept, err := marshalPlain(kept)
		if err != nil {
			return body
		}
		out = append(out, withTopValue(m, "content", encKept))
	}
	if !changed {
		return body
	}
	arr, err := marshalPlain(out)
	if err != nil {
		return body
	}
	return withTopValue(body, "messages", arr)
}

// ownCardsOut is a Messages request, relayed as the client wrote it,
// without the cards magpie gave it, which no upstream ran or was offered:
// a server_tool_use (never the advisor's), web_search_tool_result or
// web_fetch_tool_result block of an ownCardID id, and a card sent back as
// a client call (ownCardCall) with the tool_result answering it. A body
// with none comes back byte for byte, and a message with none as it came;
// a message left with nothing goes.
func ownCardsOut(body []byte) []byte {
	gone := map[string]bool{} // the cards sent back as calls
	return dropSrvBlocks(body, func(bl srvBlock) bool {
		switch bl.Type {
		case "server_tool_use", "tool_use":
			if !ownCardCall(bl.Name, bl.ID) {
				return false
			}
			if bl.Type == "tool_use" {
				gone[bl.ID] = true
			}
			return true
		case "web_search_tool_result", "web_fetch_tool_result":
			return ownCardID(bl.ToolUseID)
		case "tool_result":
			return gone[bl.ToolUseID]
		}
		return false
	})
}
