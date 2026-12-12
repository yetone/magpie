package agent

import (
	"testing"

	"github.com/yetone/magpie/internal/catalog"
)

// Pi's codemode takes JavaScript under a Lark grammar, which pi-ai sends as
// a custom tool only to a model whose compat says
// supportsOpenAIGrammarTools, as its own catalog says it of every GPT on
// OpenAI's Responses API, the ChatGPT sign-in's included. Without it
// codemode went to GPT on a Codex account as a function taking
// {"code": string}, and the model wrote millions of characters of blank
// space into it (我只会玩单机 on Discord). A model served on Responses
// itself is told so; one only put on Responses by the user's pick, or on
// another API, isn't.
func TestPiTellsResponsesModelsGrammarTools(t *testing.T) {
	gpt := catalog.Model{ID: "codex/gpt-6.3-astra", APIs: []string{"responses"}}
	claude := catalog.Model{ID: "anthropic/claude-sonnet-5", APIs: []string{"anthropic"}}
	glm := catalog.Model{ID: "zai/glm-5.3", APIs: []string{"chat"}}
	for _, c := range []struct {
		name    string
		m       catalog.Model
		on      string
		strict  bool
		grammar bool
	}{
		{"gpt on its own api", gpt, "", true, true},
		{"gpt on the user's responses", gpt, "openai-responses", true, true},
		{"gpt on the user's chat", gpt, "openai-completions", false, false},
		{"claude on its own api", claude, "", false, false},
		{"claude on the user's responses", claude, "openai-responses", true, false},
		{"glm on its own api", glm, "", false, false},
		{"glm on the user's responses", glm, "openai-responses", true, false},
	} {
		e := piModelOn(c.m, "http://127.0.0.1:3425", true, c.on)
		compat, _ := e["compat"].(map[string]any)
		if got := compat["supportsStrictMode"] == true; got != c.strict {
			t.Errorf("%s: supportsStrictMode %v, want %v (%v)", c.name, got, c.strict, e)
		}
		if got := compat["supportsOpenAIGrammarTools"] == true; got != c.grammar {
			t.Errorf("%s: supportsOpenAIGrammarTools %v, want %v (%v)", c.name, got, c.grammar, e)
		}
	}
}
