//go:build packedassets

package codexcat

import (
	"bytes"
	"compress/gzip"
	"io"

	_ "embed"
)

// A release build embeds Codex's bundled instructions gzipped
// (build/datapack, run by the Makefile before it builds): 33KB, not
// 284KB. bundled unpacks them once, the first time a model asks.
//
//go:embed codex_instructions.json.gz
var bundledGz []byte

func bundledJSON() []byte {
	zr, err := gzip.NewReader(bytes.NewReader(bundledGz))
	if err != nil {
		panic("codexcat: packed instructions: " + err.Error())
	}
	b, err := io.ReadAll(zr)
	if err != nil {
		panic("codexcat: packed instructions: " + err.Error())
	}
	return b
}
