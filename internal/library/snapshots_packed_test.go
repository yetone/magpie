//go:build packedassets

package library

import (
	"bytes"
	"os"
	"testing"
)

// A release build's market lists are the tree's, byte for byte.
// Run after `go run ./build/datapack` (make assets-pack).
func TestPackedSnapshotsAreTheTree(t *testing.T) {
	for name, got := range map[string]func() []byte{
		"market_servers.json": serversSnapshot,
		"market_skills.json":  skillsSnapshot,
		"market_claude.json":  claudeSnapshot,
		"market_pi.json":      piSnapshot,
	} {
		want, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got(), want) {
			t.Errorf("the packed %s is not the tree's", name)
		}
	}
}
