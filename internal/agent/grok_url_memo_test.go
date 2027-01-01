package agent

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// bigGrokConfig is a Grok Build config with one magpie model table for
// each of n catalog models, as a sync writes them, all at url.
func bigGrokConfig(n int, url string) string {
	var b strings.Builder
	b.WriteString("[session]\nauto_compact_threshold_percent = 80\n")
	for i := range n {
		fmt.Fprintf(&b, "\n[model.\"magpie/p%03d/m\"]\nmodel = \"p%03d/m\"\nbase_url = %q\napi_key = \"magpie\"\ncontext_window = 200000\napi_backend = \"chat_completions\"\n", i, i, url)
	}
	return b.String()
}

// TestGrokURLReadOnce: billion-context's keeper asks GrokURL every 30 s.
// It parses the config once, until the config changes, and a changed or
// removed config is read again.
func TestGrokURLReadOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	a := &Agent{ID: "grok", Path: path}
	if got := GrokURL(a); got != "" {
		t.Fatalf("no config: GrokURL = %q", got)
	}
	const gw, bili = "http://127.0.0.1:3425/v1", "http://127.0.0.1:8787/bili/http://127.0.0.1:3425/v1"
	if err := os.WriteFile(path, []byte(bigGrokConfig(200, gw)), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := GrokURL(a); got != gw {
		t.Fatalf("GrokURL = %q, want %q", got, gw)
	}
	parse := testenv.AllocsPerRun(5, func() { grokURLOf([]byte(bigGrokConfig(200, gw))) })
	again := testenv.AllocsPerRun(20, func() {
		if GrokURL(a) != gw {
			t.Fatal("changed")
		}
	})
	if again > 20 || again*50 > parse {
		t.Fatalf("an unchanged config: %.0f allocations a read, a parse is %.0f", again, parse)
	}
	if err := os.WriteFile(path, []byte(bigGrokConfig(200, bili)), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := GrokURL(a); got != bili {
		t.Fatalf("after a change: GrokURL = %q, want %q", got, bili)
	}
	if err := os.WriteFile(path, []byte("[model\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := GrokURL(a); got != "" {
		t.Fatalf("a config that doesn't parse: GrokURL = %q", got)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if got := GrokURL(a); got != "" {
		t.Fatalf("removed: GrokURL = %q", got)
	}
}

func BenchmarkGrokURL(b *testing.B) {
	path := filepath.Join(b.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(bigGrokConfig(200, "http://127.0.0.1:3425/v1")), 0o600); err != nil {
		b.Fatal(err)
	}
	a := &Agent{ID: "grok", Path: path}
	b.ReportAllocs()
	for b.Loop() {
		GrokURL(a)
	}
}
