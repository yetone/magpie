package tuitools

import "crypto/rand"

// randomBytes fills b from the system's random source. On Windows tuitools
// runs inside the whole magpie, which links crypto/rand anyway.
func randomBytes(b []byte) error {
	_, err := rand.Read(b)
	return err
}
