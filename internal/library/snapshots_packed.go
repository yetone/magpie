//go:build packedassets

package library

import (
	"bytes"
	"compress/gzip"
	"io"

	_ "embed"
)

// A release build embeds the market lists gzipped (build/datapack, run by
// the Makefile before it builds): ~0.75MB smaller. Each is unpacked when
// it is read and let go after; every reader keeps what it makes of it.

//go:embed market_servers.json.gz
var serversGz []byte

//go:embed market_skills.json.gz
var skillsGz []byte

//go:embed market_claude.json.gz
var claudeGz []byte

//go:embed market_pi.json.gz
var piGz []byte

func serversSnapshot() []byte { return gunzip(serversGz) }
func skillsSnapshot() []byte  { return gunzip(skillsGz) }
func claudeSnapshot() []byte  { return gunzip(claudeGz) }
func piSnapshot() []byte      { return gunzip(piGz) }

// gunzip panics on a bad file: it was made by the build, so it is the
// build that is broken.
func gunzip(gz []byte) []byte {
	zr, err := gzip.NewReader(bytes.NewReader(gz))
	if err != nil {
		panic("library: a packed market list: " + err.Error())
	}
	b, err := io.ReadAll(zr)
	if err != nil {
		panic("library: a packed market list: " + err.Error())
	}
	return b
}
