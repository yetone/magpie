//go:build packedhelper

package helperexe

import (
	_ "embed"
	"strings"
)

// The small program and its SHA-256, built for this system by the
// Makefile before the release (helper-pack); not kept in git.
var (
	//go:embed helper.bin
	packed []byte
	//go:embed helper.sum
	packedSum string
)

func init() {
	bin, sum = packed, strings.TrimSpace(packedSum)
}
