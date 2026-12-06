package tui

import (
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/agent"
)

// A query of several words finds a model each word matches, in its id or
// its note (#9274, pwn2ooown: "mistral glm" found nothing, while "mistral"
// and "glm" each did).
func TestPickerMatchesEveryWord(t *testing.T) {
	items := []agent.Option{
		{Value: "magpie/claude/claude-opus-4-7", Note: "Claude Opus 4.7 · Claude"},
		{Value: "magpie/mistral/zai-glm-5-3", Note: "GLM 5.3 · Mistral"},
		{Value: "magpie/mistral/mistral-large-3", Note: "Mistral Large 3 · Mistral"},
		{Value: "magpie/zcode/glm-5-turbo", Note: "GLM 5 Turbo · ZCode"},
	}
	const (
		opus   = "magpie/claude/claude-opus-4-7"
		glm53  = "magpie/mistral/zai-glm-5-3"
		large  = "magpie/mistral/mistral-large-3"
		zturbo = "magpie/zcode/glm-5-turbo"
	)
	// first: the matches the list starts with; not: what it never has. A
	// word matches as one query alone does, a subsequence too
	// (mistral-large-3 has g…l…m), so the rest is the ranking's
	for _, c := range []struct {
		q          string
		first, not []string
	}{
		{"mistral glm", []string{glm53}, []string{opus, zturbo}},
		{"  glm   mistral ", []string{glm53}, []string{opus, zturbo}},
		// one word in the id, the other in the note
		{"zcode turbo", []string{zturbo}, []string{opus, glm53, large}},
		{"glm 5.3", []string{glm53}, []string{opus, large, zturbo}},
		{"mistral nothing", nil, []string{opus, glm53, large, zturbo}},
		// a single word is matched as before, the best first
		{"glm", []string{zturbo, glm53}, []string{opus}},
	} {
		p := picker{input: newInput(""), items: items}
		p.input.SetValue(c.q)
		p.refilter()
		var got []string
		for _, i := range p.match {
			got = append(got, items[i].Value)
		}
		if len(got) < len(c.first) || !slices.Equal(got[:len(c.first)], c.first) || slices.ContainsFunc(got, func(v string) bool { return slices.Contains(c.not, v) }) {
			t.Errorf("%q: got %q, want it to start %q and have none of %q", c.q, got, c.first, c.not)
		}
		if c.first == nil && len(got) > 0 {
			t.Errorf("%q: got %q, want none", c.q, got)
		}
	}
}
