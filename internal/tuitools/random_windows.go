package tuitools

import "crypto/rand"

// Random fills b from the system's random source. On Windows tuitools
// runs inside the whole magpie, which links crypto/rand anyway.
func Random(b []byte) error {
	_, err := rand.Read(b)
	return err
}
