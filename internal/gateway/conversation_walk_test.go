package gateway

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// conversationID and historyID walk a request's turns only as far as its
// opening goes. Every id is the one it was when every turn was listed
// first: a change here moves every running conversation onto another
// account.
func TestConversationIDAsListed(t *testing.T) {
	var bodies []string
	for _, p := range openingProtocols() {
		blocks := []string{
			p.user(openingEnv), p.user(openingAsked), p.user(openingOther),
			p.reply("done"), p.image,
			`{"role":"system","content":"rules"}`, `{"role":"developer","content":"rules"}`,
			`{"role":"tool","tool_call_id":"c","content":"out"}`,
			`{"type":"function_call_output","call_id":"c","output":"out"}`,
			`{"role":"user","content":[{"type":"tool_result","tool_use_id":"c","content":"out"}]}`,
			`"a string turn"`, `7`, `null`,
		}
		var walk func(turns []string)
		walk = func(turns []string) {
			bodies = append(bodies, p.body(turns...))
			if len(turns) == 4 {
				return
			}
			for _, b := range blocks {
				walk(append(turns[:len(turns):len(turns)], b))
			}
		}
		walk(nil)
	}
	bodies = append(bodies,
		``, `{}`, `not json`, `{"messages":`, `[]`,
		`{"messages":[]}`, `{"messages":[ ]}`, `{"messages":null}`, `{"messages":"x"}`,
		`{"messages":[],"contents":[{"parts":[{"text":"hi"}]}]}`,
		`{"messages":[],"input":[{"role":"user","content":"hi"}]}`,
		`{"contents":[],"input":[{"role":"user","content":"hi"}]}`,
		`{"input":"hi"}`, `{"input":""}`, `{"input":[]}`, `{"input":null}`, `{"input":{"role":"user"}}`,
		`{"messages":[{"role":"assistant","content":"x"}]}`,
		`{"messages":[{"role":"assistant","content":"x"}],"input":"hi"}`,
		`{"contents":[{"role":"model","parts":[]}]}`,
		`{"messages":[{"role":"user","content":"a"},{"role":"user","content":"b"}],"contents":[{"parts":[]}]}`,
		` { "messages" : [ { "role" : "user" , "content" : "a" } , { "role" : "user" , "content" : "b" } ] } `,
	)
	for _, proto := range []provider.Protocol{provider.Anthropic, provider.Chat, provider.Responses, provider.Gemini} {
		bodies = append(bodies, string(largeConversation(proto, "m", 20_000)))
	}
	for _, b := range bodies {
		if got, want := conversationID(http.Header{}, []byte(b)), conversationIDListed(http.Header{}, []byte(b)); got != want {
			t.Fatalf("%.300s\nid %s, listed %s", b, got, want)
		}
		if got, want := historyID([]byte(b)), historyIDListed([]byte(b)); got != want {
			t.Fatalf("%.300s\nhistory %s, listed %s", b, got, want)
		}
	}
	t.Logf("%d bodies", len(bodies))
}

// A long conversation's id lists none of its turns.
func TestConversationIDListsNoTurns(t *testing.T) {
	for _, proto := range []provider.Protocol{provider.Anthropic, provider.Chat, provider.Responses} {
		body := largeConversation(proto, "m", 150_000)
		r := testing.Benchmark(func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				conversationID(http.Header{}, body)
			}
		})
		if r.AllocedBytesPerOp() > 4<<10 {
			t.Errorf("%s: %d bytes for a %d KB request's id", proto, r.AllocedBytesPerOp(), len(body)>>10)
		}
		r = testing.Benchmark(func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				historyID(body)
			}
		})
		if r.AllocedBytesPerOp() > 4<<10 {
			t.Errorf("%s: %d bytes for a %d KB request's history id", proto, r.AllocedBytesPerOp(), len(body)>>10)
		}
	}
}

func BenchmarkConversationID(b *testing.B) {
	for _, proto := range []provider.Protocol{provider.Anthropic, provider.Chat, provider.Responses} {
		body := largeConversation(proto, "m", 150_000)
		b.Run(string(proto), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				conversationID(http.Header{}, body)
			}
		})
	}
}

// conversationIDListed is conversationID as it was before its turns were
// walked: every turn listed first.
func conversationIDListed(in http.Header, body []byte) string {
	for _, h := range sessionHeaders {
		if v := sessionIn(in, h); v != "" {
			return v
		}
	}
	var m struct {
		Messages json.RawMessage `json:"messages"`
		Input    json.RawMessage `json:"input"`
		Contents json.RawMessage `json:"contents"`
	}
	// An undecodable body still gets an id: the hash of the whole body.
	_ = decodeJSONView(body, &m)
	// The turns are the body's own bytes, not a copy of each: this runs on
	// every request, and a 1.5 MB conversation's copy was ~2.8 MB of each
	// request's allocations (yg6888 on X).
	items, contents := elementsOf(m.Messages), elementsOf(m.Contents)
	geminiContents := len(items) == 0 && len(contents) > 0
	if geminiContents {
		items = contents // Gemini generateContent repeats the first user turn.
	}
	if len(items) == 0 {
		items = elementsOf(m.Input)
	}
	first := []byte(m.Input)
	if len(items) > 0 {
		first = items[0]
	}
	if len(first) == 0 {
		first = body
	}
	opening := [][]byte{first}
	for i, it := range items {
		var r struct {
			Role string `json:"role"`
		}
		// Gemini treats an omitted role as user; Chat and Responses do not.
		if decodeJSONView(it, &r) == nil && (r.Role == "user" || (geminiContents && r.Role == "")) {
			opening = conversationOpeningListed(items[i:], geminiContents)
			break
		}
	}
	h := sha256.New()
	if len(opening) == 1 {
		h.Write(opening[0])
	} else {
		w := bufio.NewWriterSize(h, 512)
		for i, msg := range opening {
			if i > 0 {
				w.WriteByte('\n') // two messages never hash as one message's bytes
			}
			writeOpening(w, msg)
		}
		w.Flush()
	}
	return "magpie-" + hex.EncodeToString(h.Sum(nil)[:12])
}
func conversationOpeningListed(items []json.RawMessage, gemini bool) [][]byte {
	open := [][]byte{items[0]}
	for _, it := range items[1:] {
		var r struct {
			Role string `json:"role"`
		}
		if decodeJSONView(it, &r) != nil {
			break
		}
		if r.Role == "system" || r.Role == "developer" {
			continue
		}
		if r.Role != "user" && !(gemini && r.Role == "") {
			break
		}
		if len(open) == 1 {
			// read only once another user message follows: most
			// conversations open on one, which goes alone either way
			if theirs, result := userOpens(open[0]); theirs || result {
				break
			}
		}
		theirs, result := userOpens(it)
		if result {
			break
		}
		open = append(open, it)
		if theirs {
			return open
		}
	}
	return open[:1]
}

// historyIDListed is historyID as it was before its turns were walked.
func historyIDListed(body []byte) string {
	var m struct {
		Messages json.RawMessage `json:"messages"`
		Input    json.RawMessage `json:"input"`
	}
	if decodeJSONView(body, &m) != nil {
		return ""
	}
	items := elementsOf(m.Messages)
	if len(items) == 0 {
		items = elementsOf(m.Input)
	}
	h := sha256.New()
	w := bufio.NewWriterSize(h, 512)
	n := 0
	for _, it := range items {
		var r struct {
			Role string `json:"role"`
		}
		if decodeJSONView(it, &r) != nil {
			return ""
		}
		if r.Role == "system" || r.Role == "developer" {
			continue
		}
		if n > 0 {
			w.WriteByte('\n')
		}
		n++
		writeOpening(w, it)
		if r.Role != "user" {
			if n == 1 {
				return "" // a history cut by its client: no opening to name
			}
			w.Flush()
			return "magpie-history-" + hex.EncodeToString(h.Sum(nil)[:12])
		}
	}
	return ""
}
