//go:build packedassets

package codexcat

import (
	"bytes"
	"os"
	"testing"
)

// A release build's bundled instructions are the tree's, byte for byte.
// Run after `go run ./build/datapack` (make assets-pack).
func TestPackedBundledIsTheTree(t *testing.T) {
	want, err := os.ReadFile("codex_instructions.json")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(bundledJSON(), want) {
		t.Error("the packed codex_instructions.json is not the tree's")
	}
}
