package gui

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// A preset's note is shown under its name, in the Add sheet and in the head of
// its provider's editor, through t(): one that i18n.js doesn't hold is English
// for everybody. A note of names only reads the same in every language.
func TestEveryPresetNoteIsInEveryLanguage(t *testing.T) {
	sandboxHome(t)
	names := map[string]bool{
		"Gemini Developer API":               true,
		"Nexus Auto · Pro, Team, Enterprise": true,
		"Token Plan · 西南-贵阳一":                true,
		"星辰MaaS · 中国电信":                      true,
		"火山方舟 · Coding / Agent Plan":         true,
		"魔搭 · API-Inference":                 true,
	}
	words, err := os.ReadFile("assets/i18n.js")
	if err != nil {
		t.Fatal(err)
	}
	lines := map[string]int{}
	for line := range strings.Lines(string(words)) {
		if key, _, ok := strings.Cut(strings.TrimSpace(line), `": `); ok {
			lines[key+`"`]++
		}
	}
	seen := map[string]bool{}
	for _, p := range provider.Presets() {
		if p.Note == "" || seen[p.Note] {
			continue
		}
		seen[p.Note] = true
		raw, _ := json.Marshal(p.Note)
		n := lines[string(raw)]
		if names[p.Note] {
			if n != 0 {
				t.Errorf("preset %s: note %q is listed as names only, and i18n.js holds it %d times", p.ID, p.Note, n)
			}
			continue
		}
		if n != 5 {
			t.Errorf("preset %s: note %q stands %d times in i18n.js, want 5 (zh, zh-TW, ja, de, ko)", p.ID, p.Note, n)
		}
	}
	if len(seen) < 30 {
		t.Fatalf("looked at only %d notes", len(seen))
	}
	for note := range names {
		if !seen[note] {
			t.Errorf("no preset has the note %q any more", note)
		}
	}
}
