package provider

import (
	"regexp"
	"strings"
	"testing"
)

func TestSlugMatchesRegex(t *testing.T) {
	re := regexp.MustCompile(`[^a-z0-9]+`)
	cases := []string{
		"",
		"openai",
		"gpt-5-4-mini",
		"Claude 3.7 Sonnet (Thinking)",
		"---foo---bar---",
		"___A__B_1_2___",
		"auto/deepseek-r1:free",
		"中文模型-v2.0",
		"kelvin-\u212a-test",
		"longs-\u017f-test",
		strings.Repeat("AbC_123!", 20),
	}
	for _, in := range cases {
		want := strings.Trim(re.ReplaceAllString(strings.ToLower(in), "-"), "-")
		if got := Slug(in); got != want {
			t.Errorf("Slug(%q) = %q, want %q", in, got, want)
		}
	}
	if allocs := testing.AllocsPerRun(50, func() {
		if Slug("claude-sonnet-4-5") != "claude-sonnet-4-5" {
			t.Fatal("mismatch")
		}
	}); allocs != 0 {
		t.Errorf("canonical Slug allocated %.1f times, want 0", allocs)
	}
}

func BenchmarkMatchDisabled(b *testing.B) {
	list := make([]string, 30)
	for i := range list {
		list[i] = "  OpenRouter/Vendor-" + string(rune('A'+i%26)) + "/*-Preview  "
	}
	names := []string{"claude-sonnet-4-5", "anthropic/claude-sonnet-4-5", "Claude-Sonnet-4-5-Thinking"}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if _, ok := matchDisabled(list, names...); ok {
			b.Fatal("unexpected match")
		}
	}
}

func TestMatchDisabledMatchesLowercaseGlob(t *testing.T) {
	list := []string{"", "  ", " OpenRouter/*:Free ", "gpt-5-?", "Anthropic/Claude-*-Preview", "中文/*模型"}
	cases := [][]string{
		{"openrouter/deepseek:free"},
		{"OPENROUTER/DEEPSEEK:FREE"},
		{"gpt-5-4"},
		{"GPT-5-X"},
		{"gpt-5-10"},
		{"foo", "anthropic/claude-sonnet-preview"},
		{"中文/测试模型"},
		{"unrelated/model"},
	}
	for _, names := range cases {
		gotPat, gotOK := matchDisabled(list, names...)
		wantPat, wantOK := "", false
		for _, pat := range list {
			lp := strings.ToLower(strings.TrimSpace(pat))
			if lp == "" {
				continue
			}
			for _, n := range names {
				if n != "" && globMatch(lp, strings.ToLower(n)) {
					wantPat, wantOK = pat, true
					break
				}
			}
			if wantOK {
				break
			}
		}
		if gotPat != wantPat || gotOK != wantOK {
			t.Errorf("matchDisabled(%v) = (%q, %v), want (%q, %v)", names, gotPat, gotOK, wantPat, wantOK)
		}
	}
	if allocs := testing.AllocsPerRun(50, func() {
		_, _ = matchDisabled(list[:5], "claude-sonnet-4-5", "anthropic/claude-sonnet-4-5")
	}); allocs != 0 {
		t.Errorf("ASCII matchDisabled allocated %.1f times, want 0", allocs)
	}
}
