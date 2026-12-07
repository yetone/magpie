package fasttools

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func seedSearchTree(b *testing.B, crlf bool) (string, []string) {
	b.Helper()
	dir := b.TempDir()
	nl := "\n"
	if crlf {
		nl = "\r\n"
	}
	line := "func processRequest(ctx context.Context, payload []byte) error { return nil }" + nl
	body := strings.Repeat(line, 120) // ~9.5 KB per file
	files := make([]string, 150)
	for i := range files {
		rel := fmt.Sprintf("pkg%02d/file_%03d.go", i%10, i)
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			b.Fatal(err)
		}
		content := body
		if i == 140 {
			content += "const TargetSentinelToken = \"found\"" + nl
		}
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			b.Fatal(err)
		}
		files[i] = rel
	}
	return dir, files
}

func BenchmarkFasttoolsTextSearch(b *testing.B) {
	for _, tc := range []struct {
		name       string
		crlf       bool
		ignoreCase bool
		pattern    string
	}{
		{"lf_case", false, false, "TargetSentinelToken"},
		{"lf_nocase", false, true, "targetsentineltoken"},
		{"crlf_nocase", true, true, "targetsentineltoken"},
	} {
		b.Run(tc.name, func(b *testing.B) {
			dir, files := seedSearchTree(b, tc.crlf)
			q := query{Kind: "text", Pattern: tc.pattern, IgnoreCase: tc.ignoreCase, Max: 20}
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				out, err := runQuery(dir, q, func() ([]string, error) { return files, nil })
				if err != nil || !strings.Contains(out, "file_140.go") {
					b.Fatalf("out=%q err=%v", out, err)
				}
			}
		})
	}
}
