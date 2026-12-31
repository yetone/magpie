package gui

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// The page's own scripts share one scope: a function declared a second time
// takes the first one's place without a word, wherever the first is called.
// Settings' new renderModels(s, keep) took a provider editor's renderModels(p)
// that way, and no editor opened.
func TestCoreFunctionsHaveOneName(t *testing.T) {
	page, err := os.ReadFile("assets/index.html")
	if err != nil {
		t.Fatal(err)
	}
	said := map[string]string{}
	decl := regexp.MustCompile(`(?m)^(?:async )?function\*? ([\w$]+)\(`)
	for _, m := range regexp.MustCompile(`<script src="([^"?]+)`).FindAllStringSubmatch(string(page), -1) {
		b, err := os.ReadFile(filepath.Join("assets", m[1]))
		if os.IsNotExist(err) {
			continue // served, not a file (boot.js)
		}
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range decl.FindAllStringSubmatch(string(b), -1) {
			if at, ok := said[f[1]]; ok {
				t.Errorf("function %s is declared in %s and again in %s: the later one is called for both, so give it another name", f[1], at, m[1])
			}
			said[f[1]] = m[1]
		}
	}
	if len(said) < 1000 {
		t.Errorf("only %d functions found: the pattern no longer reads the scripts", len(said))
	}
}
