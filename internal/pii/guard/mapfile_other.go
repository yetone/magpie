//go:build !unix

package guard

import "os"

// mapsFiles says readMapped maps; writePrep writes only where it does.
const mapsFiles = false

// readMapped is the file at path, read onto the heap: Windows keeps a
// mapped file from being renamed over or removed, which a new model
// revision does.
func readMapped(path string) ([]byte, bool, error) {
	b, err := os.ReadFile(path)
	return b, false, err
}
