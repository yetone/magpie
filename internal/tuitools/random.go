//go:build !windows

package tuitools

import (
	"io"
	"os"
)

// randomBytes fills b from the system's random source. crypto/rand would
// bring its FIPS generator, math/big and math/rand with it (~30 packages)
// into the small helper program, which needs 36 random bytes a run.
func randomBytes(b []byte) error {
	f, err := os.Open("/dev/urandom")
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.ReadFull(f, b)
	return err
}
