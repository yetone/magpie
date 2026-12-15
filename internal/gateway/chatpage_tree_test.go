//go:build !packedassets

package gateway

import "testing"

// chatDemoRelease is the release's zip: the embedded one, as published.
func chatDemoRelease(t *testing.T) []byte { return chatDemoZip }
