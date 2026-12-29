package gateway

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// Each thought of a message was added to a copy of all those before it, as
// were a reply's words with thoughts between them and what tells a message
// of nothing but images from another: 120,000 thoughts, a request of 13 MB,
// had 380 GB copied.
func TestManyThoughtsInAMessage(t *testing.T) {
	const n = 120_000 // of 4 values each: under valuesMost
	setup(t, provider.Chat, &fake{t: t, reply: "data: " + `{"id":"c","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"role":"assistant","content":"hello"},"finish_reason":"stop"}]}` + "\n\ndata: [DONE]\n\n"})
	var b strings.Builder
	b.WriteString(`{"model":"fake/m1","max_tokens":64,"messages":[{"role":"user","content":"hi"},{"role":"assistant","content":[`)
	for i := range n {
		fmt.Fprintf(&b, `{"type":"thinking","thinking":"thought %06d of a good many, and none is said twice","signature":"s"},`, i)
	}
	b.WriteString(`{"type":"text","text":"done"}]},{"role":"user","content":"go on"}]}`)
	inOneGo(t, "120,000 thoughts of a message", func() {
		if code, said := post(t, "/v1/messages", b.String()); code != 200 || !strings.Contains(said, "hello") {
			t.Fatalf("answered %d %.300s", code, said)
		}
	})
}

func TestManyThoughtsBetweenAReplysWords(t *testing.T) {
	const n = 100_000
	var parts []Part
	var words, thoughts strings.Builder
	for i := range n {
		w, th := fmt.Sprintf("word %06d of the reply, and none is said twice ", i), fmt.Sprintf("thought %06d of it, and none is said twice ", i)
		words.WriteString(w)
		thoughts.WriteString(th)
		parts = append(parts, Part{Kind: Thinking, Text: th}, Part{Kind: Text, Text: w})
	}
	inOneGo(t, "100,000 thoughts between a reply's words", func() {
		var got struct {
			Choices []struct {
				Message struct {
					Content string `json:"content"`
					Thought string `json:"reasoning_content"`
				} `json:"message"`
			} `json:"choices"`
		}
		if err := json.Unmarshal(renderChat(Result{Parts: parts}, "m1", nil), &got); err != nil || len(got.Choices) != 1 {
			t.Fatal(err)
		}
		if m := got.Choices[0].Message; m.Content != words.String() || m.Thought != thoughts.String() {
			t.Fatalf("%d bytes of words and %d of thoughts", len(m.Content), len(m.Thought))
		}
	})
}

func TestManyImagesTellATurn(t *testing.T) {
	const n = 300_000
	turn := func(last string) *Request {
		m := Message{Role: "user"}
		for range n {
			m.Parts = append(m.Parts, Part{Kind: Image, MediaType: "image/png", Data: "aGk="})
		}
		m.Parts = append(m.Parts, Part{Kind: Image, MediaType: "image/png", Data: last})
		return &Request{Messages: []Message{m}}
	}
	inOneGo(t, "a turn of 300,000 images", func() {
		one, nth := turnSaid(turn("aGk="))
		if one == "" || nth != 1 {
			t.Fatalf("the turn is %q, %d", one, nth)
		}
		if other, _ := turnSaid(turn("aGkgdGhlcmU=")); other == one {
			t.Fatal("another image is the same turn")
		}
	})
}

// What a reply said between its calls goes ahead of the first of them:
// each such message moved every call of the turn so far one place on.
func TestManyMessagesBetweenCalls(t *testing.T) {
	const n = 100_000
	var items, calls, results []string
	for i := range n {
		items = append(items, fmt.Sprintf(`{"type":"message","role":"assistant","content":"m%d"}`, i))
		calls = append(calls, fmt.Sprintf(`{"type":"function_call","call_id":"c%d","name":"read","arguments":"{}"}`, i))
		results = append(results, fmt.Sprintf(`{"type":"function_call_output","call_id":"c%d","output":"ok"}`, i))
	}
	var came []string
	for i := range n {
		came = append(came, calls[i], items[i])
	}
	body := []byte(`{"input":[` + strings.Join(came, ",") + "," + strings.Join(results, ",") + `]}`)
	want := `{"input":[` + strings.Join(items, ",") + "," + strings.Join(calls, ",") + "," + strings.Join(results, ",") + `]}`
	inOneGo(t, "100,000 messages between calls", func() {
		if got := joinToolRuns(body); string(got) != want {
			t.Fatalf("%d bytes, want %d: %.300s", len(got), len(want), got)
		}
	})
}

// A reply's texts in a row are compared as one, each added to a copy of
// those before it.
func TestManyTextsHeardAsOne(t *testing.T) {
	const n = 150_000
	m := Message{Role: "assistant"}
	for i := range n {
		m.Parts = append(m.Parts, Part{Kind: Text, Text: fmt.Sprintf("a text %06d of a good many, and none is said twice", i)})
	}
	inOneGo(t, "150,000 texts of a reply", func() {
		if runs := heardRuns([]Message{m}, true); len(runs) != 1 || len(runs[0].parts) != 1 {
			t.Fatalf("%d runs", len(runs))
		}
	})
}

// The pages a search of an earlier turn found are its caller's to list.
func TestManyPagesOfASearch(t *testing.T) {
	const n = 150_000
	p := Part{Kind: Search, ID: "s1", Text: "magpies"}
	for i := range n {
		p.Hits = append(p.Hits, Hit{Title: "a page", URL: fmt.Sprintf("https://example.com/%06d/a-page-of-a-good-many", i)})
	}
	// only a turn Claude signed has its searches said again as calls
	signed := Part{Kind: Thinking, Text: "so", Signature: "s", SignedBy: sealAnthropic}
	inOneGo(t, "150,000 pages of a search", func() {
		if got := conversationParts("assistant", []Part{p}); len(got) != 1 || strings.Count(got[0].Text, "\n") != n {
			t.Fatalf("%d parts", len(got))
		}
		back := searchRoundsBack([]Message{{Role: "assistant", Parts: []Part{signed, p}}}, "web_search")
		if len(back) < 2 || strings.Count(back[1].Parts[0].Text, "\n- ") != n {
			t.Fatalf("%d messages", len(back))
		}
	})
}
