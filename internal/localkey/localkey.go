// Package localkey is where this computer's own key for the gateway is
// kept, and what one looks like. internal/gateway makes it and asks for it;
// magpie's helper program, which can't link the gateway, only reads it.
package localkey

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Prefix begins every local key.
const Prefix = "local-"

// Open is what a local caller sends while no local key is asked of it
// (gateway.Token).
const Open = "magpie"

// File is the key's file in magpie's config folder dir.
func File(dir string) string { return filepath.Join(dir, "local-key") }

// Read is the key path holds: "" when there is none, or what is there isn't
// one. An error is a file that couldn't be read, whose key is unknown and
// mustn't be written over.
func Read(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "", nil
		}
		return "", err
	}
	if k := strings.TrimSpace(string(b)); strings.HasPrefix(k, Prefix) && len(k) > len(Prefix)+16 {
		return k, nil
	}
	return "", nil
}
