package catalog

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// OpenCode Go's DeepSeek V4.1 Flash takes reasoning_effort "none" though
// models.dev lists low/high/max only: its request log showed 0 reasoning
// tokens for a "none" request (iwinux on Discord, 12-22). The fixture is
// models.dev's opencode-go rows for these models, fetched 12-22.
func TestOpenCodeGoDeepSeekFlashTakesNone(t *testing.T) {
	body, err := os.ReadFile(filepath.Join("testdata", "models.dev-2026-12-22-opencode-go-deepseek.json"))
	if err != nil {
		t.Fatal(err)
	}
	writeCatalog(t, string(body))
	for _, tc := range []struct{ model, want string }{
		{"deepseek-v4.1-flash", "none,low,high,max"},
		{"deepseek-v4.1-flash-fast", "none,low,high,max"},
		// not verified: listed levels as models.dev gives them
		{"deepseek-v4-pro", "high,max"},
		{"glm-5.4", "low,high,max"},
		{"qwen3.8-flash", ""},
	} {
		var got string
		found := false
		for _, m := range Provider("opencode-go") {
			if m.ID == tc.model {
				got, found = strings.Join(m.Efforts, ","), true
			}
		}
		if !found {
			t.Fatalf("opencode-go does not list %s", tc.model)
		}
		if tc.want != "" && got != tc.want {
			t.Errorf("%s efforts = %q, want %q", tc.model, got, tc.want)
		}
		if tc.want == "" && strings.Contains(got, "none") {
			t.Errorf("%s efforts = %q: none is verified for DeepSeek Flash only", tc.model, got)
		}
	}
}
