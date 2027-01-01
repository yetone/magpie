package agent

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/testenv"
)

// workbuddyList is a models.json of the size a real WorkBuddy's has
// (~180 KB): its own local models, with magpie's among them when mine.
func workbuddyList(t *testing.T, mine bool) []byte {
	t.Helper()
	var ms []map[string]any
	for i := range 300 {
		ms = append(ms, map[string]any{
			"id": fmt.Sprintf("local/model-%03d", i), "name": fmt.Sprintf("Local model %d with a long display name", i),
			"vendor": "local", "url": "http://127.0.0.1:11434/v1/chat/completions", "local": true,
			"maxInputTokens": 128000, "maxOutputTokens": 8192, "supportsToolCall": true, "supportsImages": i%2 == 0,
			"contextWindow": map[string]any{"supportedLengths": []int{32000, 64000, 128000}, "defaultLength": 128000},
			"reasoning":     map[string]any{"supportedEfforts": []string{"low", "medium", "high"}, "defaultEffort": "medium"},
		})
	}
	if mine {
		ms = append(ms, map[string]any{"id": "deepseek/pro", "vendor": magpieID, "url": "http://127.0.0.1:3425/v1/chat/completions"})
	}
	b, err := json.Marshal(ms)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// WorkBuddy's row and CodeBuddy Code's ask whether models.json has
// magpie's models on every window poll: an unchanged file is parsed
// once, and a change to it is seen at once.
func TestWorkBuddyWiredParsesAnUnchangedFileOnce(t *testing.T) {
	p := filepath.Join(t.TempDir(), "models.json")
	if err := os.WriteFile(p, workbuddyList(t, true), 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Minute)
	os.Chtimes(p, old, old)
	if !workbuddyWired(p) {
		t.Fatal("magpie's models not seen")
	}
	if n := testenv.AllocsPerRun(50, func() { workbuddyWired(p) }); n > 4 {
		t.Fatalf("%v allocations to look at an unchanged models.json", n)
	}
	if err := os.WriteFile(p, workbuddyList(t, false), 0o600); err != nil {
		t.Fatal(err)
	}
	if workbuddyWired(p) {
		t.Fatal("magpie's models taken out, still read as there")
	}
	os.Remove(p)
	if workbuddyWired(p) {
		t.Fatal("no models.json read as wired")
	}
}
