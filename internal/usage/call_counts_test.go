package usage

import (
	"strings"
	"testing"
	"unsafe"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
)

// callCounts answers as CountsCall does, asked again and again, for
// each window, provider and model.
func TestCallCountsAsCountsCall(t *testing.T) {
	ws := []provider.QuotaWindow{
		{Name: "5 hours", Pool: "Gemini"},
		{Name: "7 days", Pool: "Claude & GPT"},
		{Name: "Gemini 3.8 Flash", Model: "gemini-3.8-flash-medium", Family: "gemini-3.8-flash", Pool: "Gemini"},
		{Name: "Gemini 3.8 Pro", Model: "gemini-3.8-pro-high", Family: "gemini-3.8-pro", Pool: "Gemini"},
		{Name: "Claude Opus", Model: "claude-opus-5-5", Family: "claude-opus", Pool: "Claude & GPT"},
		{Name: "GPT-OSS", Model: "gpt-oss-120b-medium", Family: "gpt-oss"},
		{Name: "Opus only", Model: "claude-opus-5-5"},
		{Name: "All"},
	}
	qs := []provider.SubscriptionQuota{{Provider: "antigravity", User: "a@x.com", Windows: ws}, {Provider: "codex", User: "b", Windows: ws[5:]}}
	owns := map[string]func(string) string{
		"antigravity": func(m string) string { return strings.TrimPrefix(m, "agy/") },
		"codex":       func(m string) string { return m },
	}
	models := []string{"gemini-3.8-flash", "gemini-3.8-flash-medium", "Gemini-3.8-Pro-High", "agy/claude-opus-5-5", "claude-opus-5-5", "gpt-oss-120b", "gpt-oss-120b-medium", "", "o9"}
	var c callCounts
	for round := 0; round < 3; round++ {
		for q := range qs {
			for w := range qs[q].Windows {
				for _, pid := range []string{"antigravity", "codex"} {
					for _, m := range models {
						want := qs[q].Windows[w].CountsCall(qs[q].Windows, m, owns[pid])
						if got := c.of(qs, q, w, pid, m, owns[pid]); got != want {
							t.Fatalf("card %d window %q, %s %q: %v, CountsCall says %v", q, qs[q].Windows[w].Name, pid, m, got, want)
						}
					}
				}
			}
		}
	}
	if !raceOn {
		if n := testenv.AllocsPerRun(100, func() { c.of(qs, 0, 0, "antigravity", "gemini-3.8-flash", owns["antigravity"]) }); n != 0 {
			t.Fatalf("an answer asked before allocated %v times, want 0", n)
		}
	}
	// a lent model id's buffer decoded over keeps the answer kept for it
	buf := []byte("gemini-3.8-flash")
	lent := unsafe.String(&buf[0], len(buf))
	var d callCounts
	if !d.of(qs, 0, 0, "antigravity", lent, owns["antigravity"]) {
		t.Fatal("gemini-3.8-flash doesn't count in the Gemini pool")
	}
	copy(buf, "claude-opus-5-5x")
	for k := range d {
		if k.model != "gemini-3.8-flash" {
			t.Fatalf("after the buffer changed, the kept key reads %q: it was the buffer's, not a copy", k.model)
		}
	}
	if !d.of(qs, 0, 0, "antigravity", "gemini-3.8-flash", owns["antigravity"]) || d.of(qs, 0, 0, "antigravity", "claude-opus-5-5x", owns["antigravity"]) {
		t.Fatal("answers changed after the buffer did")
	}
}
