package gateway

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// modeAsk is a Responses request of blocks, each a developer's text part,
// then a reply, the mode switched to, and a question.
func modeAsk(t *testing.T, blocks []string, last string) string {
	t.Helper()
	parts := []any{}
	for _, b := range blocks {
		parts = append(parts, map[string]any{"type": "input_text", "text": b})
	}
	say := func(role, kind, s string) map[string]any {
		return map[string]any{"type": "message", "role": role, "content": []any{map[string]any{"type": kind, "text": s}}}
	}
	raw, err := json.Marshal(map[string]any{"model": "fake/m1", "stream": true, "input": []any{
		map[string]any{"type": "message", "role": "developer", "content": parts},
		say("assistant", "output_text", "ok"),
		say("developer", "input_text", last),
		say("user", "input_text", "go on"),
	}})
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// TestLatestModeDoesNotMultiply: the latest collaboration mode is said
// where each earlier one stood, so a mode that holds another's words, or
// many modes before a long one, don't make the system prompt grow past
// what was sent and modesMost.
func TestLatestModeDoesNotMultiply(t *testing.T) {
	const tag = "<collaboration_mode>"
	many := func(n int, of func(int) string) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = of(i)
		}
		return out
	}
	for _, c := range []struct {
		name   string
		blocks []string
		last   string
		most   int
	}{
		// each pass put two of what the next one looks for in one's place
		{"a mode holding the ones before it", many(14, func(int) string { return tag }), tag + tag + "x", 16 << 10},
		{"many modes before a long one", many(1500, func(i int) string {
			return tag + strings.Repeat("y", i%7) + string(rune('a'+i%26)) + "</collaboration_mode>"
		}), tag + strings.Repeat("z", 60<<10), 2 << 20},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := &fake{t: t, reply: sse(`data: {"choices":[{"index":0,"delta":{"content":"hi"},"finish_reason":"stop"}]}`, `data: [DONE]`)}
			setup(t, provider.Chat, f)
			body := modeAsk(t, c.blocks, c.last)
			if code, got := post(t, "/v1/responses", body); code != 200 {
				t.Fatalf("%d %.300s", code, got)
			}
			if len(f.got) > c.most {
				t.Errorf("a request of %d KB was sent on as %d KB", len(body)>>10, len(f.got)>>10)
			}
			if !strings.Contains(string(f.got), "go on") {
				t.Errorf("the question is gone: %.300s", f.got)
			}
		})
	}
}

// TestLatestModeTakesEachPlace: each block says the latest mode where it
// stood, the text round it as it was, and a mode quoted in the middle of
// another text stays.
func TestLatestModeTakesEachPlace(t *testing.T) {
	quoted := "A mode looks like this: " + codexPlanMode
	r, err := parse(provider.Responses, []byte(modeAsk(t, []string{"First. ", codexPlanMode, " Between. ", quoted, codexDefaultMode, " Last."}, codexDefaultMode)))
	if err != nil {
		t.Fatal(err)
	}
	if want := "First. " + codexDefaultMode + " Between. " + quoted + codexDefaultMode + " Last."; r.System != want {
		t.Errorf("system prompt\n%q\nwant\n%q", r.System, want)
	}
}
