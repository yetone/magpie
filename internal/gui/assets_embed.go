//go:build !packedassets

package gui

import (
	"crypto/sha256"
	"embed"
)

// The UI's files, as they are in the tree. A release build packs them
// (assets_packed.go).
//
//go:embed assets
var assets embed.FS

// packedSum knows no file's hash: only a release's zip says them.
func packedSum(string) (sum [sha256.Size]byte, ok bool) { return sum, false }

// letGoAssets has nothing to let go: the files are the binary's own.
func letGoAssets() bool { return false }
