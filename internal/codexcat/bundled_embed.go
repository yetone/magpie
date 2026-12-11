//go:build !packedassets

package codexcat

import _ "embed"

// Codex's bundled instructions as they are in the tree; a release build
// embeds them gzipped (bundled_packed.go).
//
//go:embed codex_instructions.json
var bundledRaw []byte

func bundledJSON() []byte { return bundledRaw }
