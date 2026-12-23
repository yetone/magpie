package catalog

import (
	"crypto/sha256"
	"encoding/hex"
	"log"
	"os"
	"time"

	"github.com/yetone/magpie/internal/lastgood"
	"github.com/yetone/magpie/internal/steady"
)

// Beside each file models.dev's catalogs are kept in is a copy of it
// (<file>.bak), the same bytes. A file cut short, zeroed by a power cut or
// gone was passed over for OpenCode's catalog or the one magpie ships with,
// weeks older: calls it doesn't price lost their price, usage counted
// every finished day again under it, and once more when models.dev's was
// fetched. A price that can't be read isn't one that changed: the copy
// answers for it, as the file did.
//
// It is not the catalog fetched before (lastgood.Keep): that one may price
// a call otherwise.

// keepCopy keeps b, a catalog that parsed and is at p now, as p's copy.
func keepCopy(p string, b []byte) {
	bak := lastgood.Bak(p)
	sum := sha256.Sum256(b)
	if fileKey(bak) == hex.EncodeToString(sum[:]) {
		return
	}
	if err := steady.WriteFile(bak, b, 0o644); err != nil {
		log.Println("catalog: keeping a copy:", err)
	}
}

// keepCopies copies each file that parses and has no copy yet: those an
// older magpie fetched. Two or three stats when each has one.
func keepCopies() {
	for _, p := range []string{CachePath(), LabsPath(), V2Path(), KeptPath()} {
		if _, err := os.Stat(lastgood.Bak(p)); err == nil {
			continue
		}
		if b, err := os.ReadFile(p); err == nil && parses(b) {
			keepCopy(p, b)
		}
	}
}

// copyOf is p's copy and when it was written, or nil when there is none
// that parses.
func copyOf(p string) ([]byte, time.Time) {
	bak := lastgood.Bak(p)
	st, err := os.Stat(bak)
	if err != nil {
		return nil, time.Time{}
	}
	b, err := os.ReadFile(bak)
	if err != nil || !parses(b) {
		return nil, time.Time{}
	}
	return b, st.ModTime()
}

func there(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}
