package gateway

import (
	"encoding/json"
	"runtime/debug"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// A text of nothing but blocks of skills is its caller's to send: each
// block was taken out a call further down than the one before, and 1.9
// million of them, a request of 78 MB, overflowed the stack and ended the
// process. What was left around them was copied anew for each.
func TestManySkillsBlocks(t *testing.T) {
	was := debug.SetMaxStack(32 << 20) // a sixteenth of what a stack may grow to
	defer debug.SetMaxStack(was)
	const block = "<available_skills>\n</available_skills>\n"
	const n = 200_000
	inOneGo(t, "200,000 blocks of skills", func() {
		b := newPromptBuilder()
		if rest := b.splitSkills(strings.Repeat(block, n), "system"); rest != "" {
			t.Fatalf("%d bytes left, %.100q", len(rest), rest)
		}
	})
	inOneGo(t, "200,000 blocks of skills with words between them", func() {
		b := newPromptBuilder()
		want := strings.Repeat("words\n\n", n-1) + "words"
		if rest := b.splitSkills(strings.Repeat("words\n"+block, n), "system"); rest != want {
			t.Fatalf("%d bytes left, want %d: %.100q", len(rest), len(want), rest)
		}
	})
	body, _ := json.Marshal(map[string]any{"model": "m", "system": strings.Repeat("words\n"+block, n),
		"messages": []any{map[string]any{"role": "user", "content": "hello"}}})
	if p := promptOf(provider.Anthropic, body); p == nil || p.Turns != 1 {
		t.Fatalf("the prompt reads as %+v", p)
	}
}
