//go:build !darwin

package skydive

import "time"

// uptime is how long this has run: only macOS has a client.
func uptime() time.Duration { return time.Since(launched) }
