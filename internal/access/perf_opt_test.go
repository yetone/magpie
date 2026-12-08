package access

import "testing"

func BenchmarkModelAllowedGlob(b *testing.B) {
	patterns := []string{"openai/gpt-*", "anthropic/claude-*-4*", "openrouter/*:free", "google/gemini-*-flash*"}
	ids := []string{
		"deepseek/deepseek-chat",
		"xai/grok-4",
		"anthropic/claude-sonnet-4-5",
		"openrouter/qwen/qwen3-coder:free",
		"openai/gpt-5.4-mini",
		"mistral/mistral-large-latest",
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		hits := 0
		for _, id := range ids {
			if ModelAllowed(patterns, id) {
				hits++
			}
		}
		if hits != 3 {
			b.Fatalf("hits=%d", hits)
		}
	}
}

func TestModelAllowedGlobMatchesRegexp(t *testing.T) {
	pats := []string{
		"openai/gpt-*",
		"anthropic/claude-*-4*",
		"openrouter/*:free",
		"a?b+c.(d)[e]*",
		"*",
		"**",
		"a*b\nc*",
		"k*s",
		"provider/mod*",
		"a*b",
	}
	ids := []string{
		"openai/GPT-5.4",
		"anthropic/Claude-Sonnet-4-5",
		"openrouter/foo/bar:FREE",
		"openrouter/foo\nbar:free",
		"a?b+c.(d)[e]xyz",
		"axb+c.(d)[e]xyz",
		"",
		"a*b",
		"A*B",
		"aXb\ncYd",
		"a\nb\ncd",
		"\u212afoo\u017f", // Kelvin sign K and Latin small letter long s
		"provider/MOD-中文",
	}
	for _, p := range pats {
		re := compileGlob(p)
		for _, id := range ids {
			got := ModelAllowed([]string{p}, id)
			want := re.MatchString(id)
			if got != want {
				t.Errorf("ModelAllowed(%q, %q) = %v, want %v", p, id, got, want)
			}
		}
	}
}
