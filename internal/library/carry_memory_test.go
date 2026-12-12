package library

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/memory"
)

func TestCarriedMemoryChoice(t *testing.T) {
	for _, tc := range []struct {
		name string
		on   bool
	}{{"off", false}, {"on", true}} {
		t.Run(tc.name, func(t *testing.T) {
			sandbox(t)
			text := "Use short answers."
			ok(t)(SaveInstructions(InstructionsChange{Shared: &text, Agents: []string{"codex"}}))
			ok(t)(SetMemoryInInstructions(tc.on))
			b, err := Collect()
			if err != nil {
				t.Fatal(err)
			}
			var other Bundle
			if err := json.Unmarshal([]byte(mustJSON(t, b)), &other); err != nil {
				t.Fatal(err)
			}
			if other.Instructions.NoMemory == tc.on {
				t.Fatal("wrong setting before import")
			}
			dest := sandbox(t)
			memSave(t, "Answer in Chinese.", memory.Preference, memory.Global)
			if _, err := memory.Publish(); err != nil {
				t.Fatal(err)
			}
			ok(t)(SetMemoryInInstructions(false))
			ok(t)(Put(&other))
			on, _, err := MemoryInInstructions()
			if err != nil {
				t.Fatal(err)
			}
			if on != tc.on {
				t.Errorf("memory in instructions after import = %v, want %v", on, tc.on)
			}
			got := read(t, filepath.Join(dest, ".codex/AGENTS.md"))
			if !strings.Contains(got, text) || strings.Contains(got, "Answer in Chinese.") != tc.on {
				t.Errorf("Codex instructions after import (want memory %t): %s", tc.on, got)
			}
		})
	}
}
