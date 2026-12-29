package gateway

import (
	"fmt"
	"maps"
	"math/rand"
	"reflect"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// splitTurn is a Chat request whose assistant's turn is split over n
// messages, each with a call no tool message answers.
func splitTurn(n int, first, text string) string {
	var b strings.Builder
	b.WriteString(`{"model":"fake/m1","messages":[{"role":"user","content":"go"}`)
	for i := range n {
		said := text
		if i == 0 {
			said = first
		}
		fmt.Fprintf(&b, `,{"role":"assistant","content":"%s","reasoning_content":"%s","tool_calls":[{"id":"c%d","type":"function","function":{"name":"f","arguments":"{}"}}]}`, said, said, i)
	}
	b.WriteString(`,{"role":"user","content":"on"}]}`)
	return b.String()
}

// A turn split over many assistant messages is joined with each text
// written once, and looked through once.
func TestTurnSplitOverManyMessagesJoinsInBounds(t *testing.T) {
	const n = 40_000
	text := strings.Repeat("word ", 20)
	f := &fake{t: t, reply: chatSSEReply("OK")}
	setup(t, provider.Chat, f)
	s := New()
	for name, first := range map[string]string{
		"much said":        text,
		"a long blank led": strings.Repeat(" ", 4<<20) + "so",
	} {
		t.Run(name, func(t *testing.T) {
			body := splitTurn(n, first, text)
			inOneGo(t, fmt.Sprintf("a turn split over %d messages", n), func() {
				if code, reply := postTo(t, s, "/v1/chat/completions", body); code != 200 {
					t.Fatalf("%d %.300s", code, reply)
				}
			})
			if got := strings.Count(string(f.got), "word word"); got < n {
				t.Errorf("%d texts went out, of %d messages", got, n)
			}
		})
	}
}

// joinedPlainly is what joinSplitChatCalls gives, joined text by text.
func joinedPlainly(msgs []map[string]any) (out []map[string]any) {
	for _, m := range msgs {
		n := len(out)
		if n == 0 || m["role"] != "assistant" || out[n-1]["role"] != "assistant" || len(chatCalls(out[n-1])) == 0 || len(chatCalls(m)) == 0 {
			out = append(out, m)
			continue
		}
		prev := out[n-1]
		prev["tool_calls"] = append(chatCalls(prev), chatCalls(m)...)
		for _, k := range []string{"content", "reasoning_content"} {
			was, isText := prev[k].(string)
			add, _ := m[k].(string)
			if strings.TrimSpace(add) == "" || prev[k] != nil && !isText {
				continue
			}
			if strings.TrimSpace(was) != "" {
				add = was + "\n\n" + add
			}
			prev[k] = add
		}
	}
	return out
}

// Turns split any way are joined as they are one text after another.
func TestSplitTurnsJoinAsBefore(t *testing.T) {
	r := rand.New(rand.NewSource(7959))
	texts := []any{nil, "", "  ", "\n", "one", " two ", "one", "three\n", []any{map[string]any{"type": "text", "text": "part"}}}
	for range 3000 {
		var a, b []map[string]any
		for i := range 1 + r.Intn(12) {
			m := map[string]any{"role": []string{"assistant", "assistant", "assistant", "user"}[r.Intn(4)]}
			for _, k := range []string{"content", "reasoning_content"} {
				if v := texts[r.Intn(len(texts))]; v != nil || r.Intn(2) == 0 {
					m[k] = v
				}
			}
			if r.Intn(5) > 0 {
				m["tool_calls"] = []map[string]any{{"id": fmt.Sprint(i)}}
			}
			a, b = append(a, m), append(b, maps.Clone(m))
		}
		if got, want := joinSplitChatCalls(a), joinedPlainly(b); !reflect.DeepEqual(got, want) {
			t.Fatalf("got  %v\nwant %v", got, want)
		}
	}
}
